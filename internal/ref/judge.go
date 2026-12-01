package ref

import (
	"bytes"
	"encoding/base64"
	"fmt"

	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/std"
)

var base64Std = base64.StdEncoding

// Result is one line an adapter writes: what a client produced for a vector.
type Result struct {
	ID        string   `json:"id"`
	SignBytes []string `json:"sign_bytes,omitempty"` // base64, one per signer, as the client signed them
	TxBytes   string   `json:"tx_bytes,omitempty"`   // base64, the bytes the client would broadcast
	Refused   string   `json:"refused,omitempty"`    // the client's error, when it would not build or sign the tx
	Skip      string   `json:"skip,omitempty"`       // why the adapter could not express this vector through the client
}

// Verdict is the outcome for one vector.
type Verdict string

const (
	Pass    Verdict = "pass"    // the node would accept the tx, and it is the tx the vector describes
	Diverge Verdict = "diverge" // the node would refuse it, or it is a different tx
	Refused Verdict = "refused" // the client would not build a tx the node accepts
	Skipped Verdict = "skip"    // the adapter cannot express the vector through this client
)

// Judgement is the checker's finding for one vector.
type Judgement struct {
	ID       string   `json:"id"`
	Verdict  Verdict  `json:"verdict"`
	Problems []string `json:"problems,omitempty"`
	Notes    []string `json:"notes,omitempty"`
}

// Judge applies, to a client's output, the checks the node applies to a tx
// before running it (decode, canonical encoding, UTF-8, ValidateBasic,
// signature over either payload rendering), and then checks that the tx is the
// one the vector describes.
func Judge(v Vector, keys []*Key, r Result) Judgement {
	j := Judgement{ID: v.ID}
	switch {
	case r.Skip != "":
		j.Verdict, j.Notes = Skipped, []string{r.Skip}
		return j
	case r.Refused != "":
		j.Verdict, j.Problems = Refused, []string{"client refused: " + r.Refused}
		return j
	}
	bad := func(f string, a ...any) { j.Problems = append(j.Problems, fmt.Sprintf(f, a...)) }
	note := func(f string, a ...any) { j.Notes = append(j.Notes, fmt.Sprintf(f, a...)) }

	// 1. The bytes the client signed.
	if len(r.SignBytes) != len(v.Signers) {
		bad("client reported %d sign payloads, the tx has %d signers", len(r.SignBytes), len(v.Signers))
	}
	for i := 0; i < len(r.SignBytes) && i < len(v.Signers); i++ {
		got, _ := base64Std.DecodeString(r.SignBytes[i])
		cur, _ := base64Std.DecodeString(v.Expect.SignBytes[i])
		leg, _ := base64Std.DecodeString(v.Expect.SignBytesLegacy[i])
		switch {
		case bytes.Equal(got, cur):
		case bytes.Equal(got, leg):
			note("signer %d signed the legacy gas_wanted/gas_fee payload (still accepted)", i)
		default:
			bad("signer %d sign payload differs from the reference: %s", i, firstDiff(got, cur))
		}
	}

	// 2. What the node does with the broadcast bytes.
	bz, err := base64Std.DecodeString(r.TxBytes)
	if err != nil || len(bz) == 0 {
		bad("no tx bytes")
		return finish(j)
	}
	var tx std.Tx
	if err := amino.Unmarshal(bz, &tx); err != nil {
		bad("tx bytes do not decode: %v", err)
		return finish(j)
	}
	unsigned := tx
	unsigned.Signatures = nil
	if err := std.ValidateUTF8(unsigned); err != nil {
		bad("node refuses (invalid UTF-8): %v", err)
	}
	if err := tx.ValidateBasic(); err != nil {
		bad("node refuses (ValidateBasic): %v", err)
	}
	if err := amino.CheckCanonical(bz, &tx); err != nil {
		bad("node refuses (non-canonical encoding, enforced since gno v1.8.0): %v", err)
	}
	if len(tx.Signatures) != len(v.Signers) {
		bad("tx carries %d signatures, the vector has %d signers", len(tx.Signatures), len(v.Signers))
	}
	for i := 0; i < len(tx.Signatures) && i < len(v.Signers); i++ {
		s, k := tx.Signatures[i], keys[v.Signers[i].Key]
		if s.PubKey == nil {
			bad("signature %d has no public key", i)
			continue
		}
		if crypto.AddressToBech32(s.PubKey.Address()) != k.Address {
			bad("signature %d public key is for %s, expected %s", i, s.PubKey.Address(), k.Address)
		}
		acc, seq, _ := accSeq(v.Signers[i])
		rendering, err := std.VerifySignaturePayload(s.PubKey, tx.SignDoc(v.ChainID, acc, seq), s.Signature)
		switch {
		case err != nil:
			bad("signature %d: node cannot build a payload: %v", i, err)
		case rendering == std.PayloadRenderingNone:
			bad("signature %d does not verify against the tx the node decodes (node refuses: unauthorized)", i)
		}
	}

	// 3. Is it the tx the vector describes? The sign doc covers msgs, fee and
	// memo, so comparing it to the reference's covers all three.
	if len(v.Signers) > 0 {
		acc, seq, _ := accSeq(v.Signers[0])
		mine, err := tx.GetSignBytes(v.ChainID, acc, seq)
		want, _ := base64Std.DecodeString(v.Expect.SignBytes[0])
		if err == nil && !bytes.Equal(mine, want) {
			bad("broadcast tx is not the vector's tx: %s", firstDiff(mine, want))
		}
	}
	if r.TxBytes != v.Expect.TxBytes {
		note("tx bytes differ from the reference encoding (hash %s, reference %s)", TxHash(bz), v.Expect.TxHash)
	}
	return finish(j)
}

func finish(j Judgement) Judgement {
	if len(j.Problems) == 0 {
		j.Verdict = Pass
	} else {
		j.Verdict = Diverge
	}
	return j
}

// firstDiff describes where two byte strings first differ, with some context,
// as text when both are printable JSON.
func firstDiff(got, want []byte) string {
	n := 0
	for n < len(got) && n < len(want) && got[n] == want[n] {
		n++
	}
	lo := max(0, n-40)
	clip := func(b []byte) string {
		hi := min(len(b), n+40)
		if lo >= len(b) {
			return `""`
		}
		return fmt.Sprintf("%q", b[lo:hi])
	}
	return fmt.Sprintf("at byte %d (lengths %d vs %d): client %s, reference %s", n, len(got), len(want), clip(got), clip(want))
}

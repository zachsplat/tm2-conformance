// Package ref is the reference side of the kit. It builds transactions with
// the same tm2 and gno.land packages the node runs, and judges what a client
// produced by the checks the node itself applies before it executes a tx.
package ref

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/crypto/bip39"
	"github.com/gnolang/gno/tm2/pkg/crypto/hd"
	"github.com/gnolang/gno/tm2/pkg/crypto/secp256k1"
	"github.com/gnolang/gno/tm2/pkg/std"

	// Registering these packages with amino is what lets "@type" names such
	// as /vm.m_call and /bank.MsgSend decode into messages.
	_ "github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	_ "github.com/gnolang/gno/tm2/pkg/sdk/auth"
	_ "github.com/gnolang/gno/tm2/pkg/sdk/bank"
)

// Key is a test key. The mnemonics are public test mnemonics; nothing signed
// with them is meant for a live network.
type Key struct {
	Mnemonic string `json:"mnemonic"`
	Account  uint32 `json:"account"`
	Index    uint32 `json:"index"`
	Note     string `json:"note,omitempty"`

	// Filled in by Derive.
	Address string `json:"address,omitempty"`
	PubKey  string `json:"pub_key,omitempty"` // base64 of the 33-byte compressed key

	priv secp256k1.PrivKeySecp256k1
}

// Derive computes the private key on the BIP-44 path m/44'/118'/account'/0/index.
func (k *Key) Derive() error {
	seed, err := bip39.NewSeedWithErrorChecking(k.Mnemonic, "")
	if err != nil {
		return err
	}
	master, ch := hd.ComputeMastersFromSeed(seed)
	params := hd.NewFundraiserParams(k.Account, crypto.CoinType, k.Index)
	der, err := hd.DerivePrivateKeyForPath(master, ch, params.String())
	if err != nil {
		return err
	}
	k.priv = secp256k1.PrivKeySecp256k1(der)
	pub := k.priv.PubKey().(secp256k1.PubKeySecp256k1)
	k.Address = crypto.AddressToBech32(pub.Address())
	k.PubKey = b64(pub[:])
	return nil
}

// Signer names a key and the account state it signs with.
type Signer struct {
	Key           int    `json:"key"`
	AccountNumber string `json:"account_number"`
	Sequence      string `json:"sequence"`
}

// Fee is the tx fee as clients take it: gas wanted and one coin.
type Fee struct {
	GasWanted string `json:"gas_wanted"`
	GasFee    string `json:"gas_fee"`
}

// Case is one hand-written input in cases/*.json.
type Case struct {
	ID      string            `json:"id"`
	Note    string            `json:"note"`
	ChainID string            `json:"chain_id"`
	Signers []Signer          `json:"signers"`
	Fee     Fee               `json:"fee"`
	Memo    string            `json:"memo"`
	Msgs    []json.RawMessage `json:"msgs"`
}

// Expect holds the reference outputs for a vector.
type Expect struct {
	SignBytes       []string `json:"sign_bytes"`        // base64, one per signer, the current rendering
	SignBytesLegacy []string `json:"sign_bytes_legacy"` // base64, the gas_wanted/gas_fee rendering the node also accepts
	Signatures      []string `json:"signatures"`        // base64, RFC 6979 secp256k1 over sign_bytes
	TxBytes         string   `json:"tx_bytes"`          // base64, the canonical amino encoding of the signed tx
	TxHash          string   `json:"tx_hash"`           // upper-case hex sha256 of tx_bytes
}

// Vector is one line of vectors.jsonl: a case with its addresses resolved and
// the reference outputs attached.
type Vector struct {
	ID      string            `json:"id"`
	Group   string            `json:"group"`
	Note    string            `json:"note"`
	ChainID string            `json:"chain_id"`
	Signers []Signer          `json:"signers"`
	Fee     Fee               `json:"fee"`
	Memo    string            `json:"memo"`
	Msgs    []json.RawMessage `json:"msgs"`
	Expect  Expect            `json:"expect"`
}

// LoadKeys reads and derives the key list.
func LoadKeys(path string) ([]*Key, error) {
	bz, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var keys []*Key
	if err := json.Unmarshal(bz, &keys); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i, k := range keys {
		if err := k.Derive(); err != nil {
			return nil, fmt.Errorf("key %d: %w", i, err)
		}
	}
	return keys, nil
}

// resolve replaces every "$keyN" string in raw with key N's address, and
// every "$pubN" with its base64 public key.
func resolve(raw json.RawMessage, keys []*Key) (json.RawMessage, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	var walk func(any) (any, error)
	walk = func(x any) (any, error) {
		switch t := x.(type) {
		case string:
			for prefix, field := range map[string]func(*Key) string{
				"$key": func(k *Key) string { return k.Address },
				"$pub": func(k *Key) string { return k.PubKey },
			} {
				if n, ok := strings.CutPrefix(t, prefix); ok {
					i, err := strconv.Atoi(n)
					if err != nil || i < 0 || i >= len(keys) {
						return nil, fmt.Errorf("bad key reference %q", t)
					}
					return field(keys[i]), nil
				}
			}
			return t, nil
		case []any:
			for i := range t {
				r, err := walk(t[i])
				if err != nil {
					return nil, err
				}
				t[i] = r
			}
		case map[string]any:
			for k := range t {
				r, err := walk(t[k])
				if err != nil {
					return nil, err
				}
				t[k] = r
			}
		}
		return x, nil
	}
	v, err := walk(v)
	if err != nil {
		return nil, err
	}
	return marshalNoEscape(v)
}

// marshalNoEscape keeps "<", ">" and "&" as written, so the vector file shows
// the same text a client is handed.
func marshalNoEscape(v any) ([]byte, error) {
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(strings.TrimSuffix(sb.String(), "\n")), nil
}

// UnsignedTx decodes a vector's messages and fee into the tx the node would
// see, with no signatures yet.
func UnsignedTx(msgs []json.RawMessage, fee Fee, memo string) (std.Tx, error) {
	var tx std.Tx
	for i, raw := range msgs {
		var m std.Msg
		if err := amino.UnmarshalJSON(raw, &m); err != nil {
			return tx, fmt.Errorf("msg %d: %w", i, err)
		}
		tx.Msgs = append(tx.Msgs, m)
	}
	gas, err := strconv.ParseInt(fee.GasWanted, 10, 64)
	if err != nil {
		return tx, fmt.Errorf("gas_wanted: %w", err)
	}
	coin, err := std.ParseCoin(fee.GasFee)
	if err != nil {
		return tx, fmt.Errorf("gas_fee: %w", err)
	}
	tx.Fee = std.NewFee(gas, coin)
	tx.Memo = memo
	return tx, nil
}

// Build turns a case into a vector.
func Build(c Case, keys []*Key) (Vector, error) {
	v := Vector{
		ID: c.ID, Group: strings.SplitN(c.ID, "/", 2)[0], Note: c.Note,
		ChainID: c.ChainID, Signers: c.Signers, Fee: c.Fee, Memo: c.Memo,
	}
	for _, raw := range c.Msgs {
		r, err := resolve(raw, keys)
		if err != nil {
			return v, fmt.Errorf("%s: %w", c.ID, err)
		}
		v.Msgs = append(v.Msgs, r)
	}
	tx, err := UnsignedTx(v.Msgs, c.Fee, c.Memo)
	if err != nil {
		return v, fmt.Errorf("%s: %w", c.ID, err)
	}
	for i, m := range tx.Msgs {
		if err := m.ValidateBasic(); err != nil {
			return v, fmt.Errorf("%s: msg %d fails ValidateBasic: %w", c.ID, i, err)
		}
	}
	want := tx.GetSigners()
	if len(want) != len(c.Signers) {
		return v, fmt.Errorf("%s: tx needs %d signers, case lists %d", c.ID, len(want), len(c.Signers))
	}
	for i, s := range c.Signers {
		k := keys[s.Key]
		if crypto.AddressToBech32(want[i]) != k.Address {
			return v, fmt.Errorf("%s: signer %d should be %s, case gives key %d (%s)", c.ID, i, want[i], s.Key, k.Address)
		}
		acc, seq, err := accSeq(s)
		if err != nil {
			return v, fmt.Errorf("%s: %w", c.ID, err)
		}
		sb, err := tx.GetSignBytes(c.ChainID, acc, seq)
		if err != nil {
			return v, fmt.Errorf("%s: %w", c.ID, err)
		}
		lb, err := tx.GetSignBytesLegacy(c.ChainID, acc, seq)
		if err != nil {
			return v, fmt.Errorf("%s: %w", c.ID, err)
		}
		sig, err := k.priv.Sign(sb)
		if err != nil {
			return v, err
		}
		tx.Signatures = append(tx.Signatures, std.Signature{PubKey: k.priv.PubKey(), Signature: sig})
		v.Expect.SignBytes = append(v.Expect.SignBytes, b64(sb))
		v.Expect.SignBytesLegacy = append(v.Expect.SignBytesLegacy, b64(lb))
		v.Expect.Signatures = append(v.Expect.Signatures, b64(sig))
	}
	if err := tx.ValidateBasic(); err != nil {
		return v, fmt.Errorf("%s: tx fails ValidateBasic: %w", c.ID, err)
	}
	bz, err := amino.Marshal(tx)
	if err != nil {
		return v, err
	}
	v.Expect.TxBytes = b64(bz)
	v.Expect.TxHash = TxHash(bz)

	// The reference must pass its own judge, or the vector is wrong.
	res := Judge(v, keys, Result{ID: v.ID, SignBytes: v.Expect.SignBytes, TxBytes: v.Expect.TxBytes})
	if res.Verdict != Pass {
		return v, fmt.Errorf("%s: reference output fails its own check: %v", c.ID, res.Problems)
	}
	return v, nil
}

func accSeq(s Signer) (uint64, uint64, error) {
	acc, err := strconv.ParseUint(s.AccountNumber, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("account_number: %w", err)
	}
	seq, err := strconv.ParseUint(s.Sequence, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("sequence: %w", err)
	}
	return acc, seq, nil
}

// TxHash is the hash the node and the explorers show for a tx.
func TxHash(bz []byte) string {
	h := sha256.Sum256(bz)
	return strings.ToUpper(hex.EncodeToString(h[:]))
}

func b64(bz []byte) string { return base64Std.EncodeToString(bz) }

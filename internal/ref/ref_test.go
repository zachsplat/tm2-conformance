package ref

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T) ([]Vector, []*Key) {
	t.Helper()
	keys, err := LoadKeys("../../vectors/v1/keys.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../../vectors/v1/vectors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var vs []Vector
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var v Vector
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		vs = append(vs, v)
	}
	return vs, keys
}

func find(t *testing.T, vs []Vector, id string) Vector {
	for _, v := range vs {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("no vector %s", id)
	return Vector{}
}

// The vector file on disk must match what Build makes from the cases now.
func TestVectorsReproduce(t *testing.T) {
	vs, keys := load(t)
	for _, v := range vs {
		c := Case{ID: v.ID, Note: v.Note, ChainID: v.ChainID, Signers: v.Signers, Fee: v.Fee, Memo: v.Memo, Msgs: v.Msgs}
		got, err := Build(c, keys)
		if err != nil {
			t.Fatalf("%s: %v", v.ID, err)
		}
		if got.Expect.TxBytes != v.Expect.TxBytes || strings.Join(got.Expect.SignBytes, ",") != strings.Join(v.Expect.SignBytes, ",") {
			t.Errorf("%s: rebuilt vector differs from the file", v.ID)
		}
	}
}

func TestJudgeReference(t *testing.T) {
	vs, keys := load(t)
	for _, v := range vs {
		j := Judge(v, keys, Result{ID: v.ID, SignBytes: v.Expect.SignBytes, TxBytes: v.Expect.TxBytes})
		if j.Verdict != Pass {
			t.Errorf("%s: %v", v.ID, j.Problems)
		}
	}
}

func TestJudgeLegacyPayloadAccepted(t *testing.T) {
	vs, keys := load(t)
	v := find(t, vs, "call/basic")
	j := Judge(v, keys, Result{ID: v.ID, SignBytes: v.Expect.SignBytesLegacy, TxBytes: v.Expect.TxBytes})
	if j.Verdict != Pass || len(j.Notes) == 0 {
		t.Fatalf("legacy payload: verdict %s, notes %v, problems %v", j.Verdict, j.Notes, j.Problems)
	}
}

func TestJudgeCatchesWrongPayload(t *testing.T) {
	vs, keys := load(t)
	v := find(t, vs, "memo/u2028")
	sb, _ := base64.StdEncoding.DecodeString(v.Expect.SignBytes[0])
	// What a client gets when it does not escape U+2028 the way Go does.
	unescaped := strings.Replace(string(sb), `\u2028`, "\u2028", 1)
	j := Judge(v, keys, Result{ID: v.ID, SignBytes: []string{base64.StdEncoding.EncodeToString([]byte(unescaped))}, TxBytes: v.Expect.TxBytes})
	if j.Verdict != Diverge {
		t.Fatalf("verdict %s, want diverge", j.Verdict)
	}
}

func TestJudgeCatchesNonCanonical(t *testing.T) {
	vs, keys := load(t)
	v := find(t, vs, "call/basic")
	bz, _ := base64.StdEncoding.DecodeString(v.Expect.TxBytes)
	// Field 4 (memo) written out as an empty string. A protobuf decoder
	// takes it; the canonical encoding leaves it out.
	bz = append(bz, 0x22, 0x00)
	j := Judge(v, keys, Result{ID: v.ID, SignBytes: v.Expect.SignBytes, TxBytes: base64.StdEncoding.EncodeToString(bz)})
	if j.Verdict != Diverge || !strings.Contains(strings.Join(j.Problems, " "), "non-canonical") {
		t.Fatalf("verdict %s, problems %v", j.Verdict, j.Problems)
	}
}

func TestJudgeCatchesBadSignature(t *testing.T) {
	vs, keys := load(t)
	v := find(t, vs, "send/basic")
	other := find(t, vs, "call/basic")
	// Valid bytes, but for another tx.
	j := Judge(v, keys, Result{ID: v.ID, SignBytes: v.Expect.SignBytes, TxBytes: other.Expect.TxBytes})
	if j.Verdict != Diverge {
		t.Fatalf("verdict %s, want diverge", j.Verdict)
	}
}

func TestJudgeRefusedAndSkip(t *testing.T) {
	vs, keys := load(t)
	v := vs[0]
	if j := Judge(v, keys, Result{ID: v.ID, Refused: "nope"}); j.Verdict != Refused {
		t.Errorf("refused: got %s", j.Verdict)
	}
	if j := Judge(v, keys, Result{ID: v.ID, Skip: "cannot"}); j.Verdict != Skipped {
		t.Errorf("skip: got %s", j.Verdict)
	}
}

func TestKeysDerive(t *testing.T) {
	_, keys := load(t)
	// The address gno's own integration tests give the test1 mnemonic.
	if keys[0].Address != "g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5" {
		t.Fatalf("key 0 derives to %s", keys[0].Address)
	}
}

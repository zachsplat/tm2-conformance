// Command gnoclient runs the vectors through gno.land/pkg/gnoclient, the Go
// client: the New*Tx builders and SignerFromKeybase.Sign. It writes one
// result line per vector, as cmd/check reads them.
//
//	go run ./adapters/gnoclient vectors/v1 > results.jsonl
//
// Like the JS adapter, it uses no network: account number and sequence come
// from the vector, the way gnoclient takes them in BaseTxCfg.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gnolang/gno/gno.land/pkg/gnoclient"
	"github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/crypto/keys"
	"github.com/gnolang/gno/tm2/pkg/sdk/auth"
	"github.com/gnolang/gno/tm2/pkg/sdk/bank"
	"github.com/gnolang/gno/tm2/pkg/std"

	"github.com/zachsplat/tm2-conformance/internal/ref"
)

// recorder is a keybase that keeps each payload it is asked to sign.
type recorder struct {
	keys.Keybase
	signed [][]byte
}

func (r *recorder) Sign(name, passphrase string, msg []byte) ([]byte, crypto.PubKey, error) {
	r.signed = append(r.signed, append([]byte(nil), msg...))
	return r.Keybase.Sign(name, passphrase, msg)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gnoclient <vector dir>")
		os.Exit(2)
	}
	dir := os.Args[1]
	keyList, err := ref.LoadKeys(filepath.Join(dir, "keys.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	f, err := os.Open(filepath.Join(dir, "vectors.jsonl"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer f.Close()
	out := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var v ref.Vector
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		res, err := runVector(v, keyList)
		if err != nil {
			res = ref.Result{ID: v.ID, Refused: err.Error()}
		}
		if err := out.Encode(res); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
}

func runVector(v ref.Vector, keyList []*ref.Key) (ref.Result, error) {
	var msgs []std.Msg
	for i, raw := range v.Msgs {
		var m std.Msg
		if err := amino.UnmarshalJSON(raw, &m); err != nil {
			return ref.Result{}, fmt.Errorf("msg %d: %w", i, err)
		}
		msgs = append(msgs, m)
	}
	var gas int64
	if _, err := fmt.Sscan(v.Fee.GasWanted, &gas); err != nil {
		return ref.Result{}, err
	}
	cfg := gnoclient.BaseTxCfg{GasFee: v.Fee.GasFee, GasWanted: gas, Memo: v.Memo}

	tx, skip, err := build(cfg, msgs)
	if skip != "" {
		return ref.Result{ID: v.ID, Skip: skip}, nil
	}
	if err != nil {
		return ref.Result{}, err
	}

	res := ref.Result{ID: v.ID}
	for _, s := range v.Signers {
		k := keyList[s.Key]
		signer, err := gnoclient.SignerFromBip39(k.Mnemonic, v.ChainID, "", k.Account, k.Index)
		if err != nil {
			return ref.Result{}, err
		}
		kb := signer.(*gnoclient.SignerFromKeybase)
		rec := &recorder{Keybase: kb.Keybase}
		kb.Keybase = rec
		var acc, seq uint64
		fmt.Sscan(s.AccountNumber, &acc)
		fmt.Sscan(s.Sequence, &seq)
		tx, err = kb.Sign(gnoclient.SignCfg{UnsignedTX: *tx, AccountNumber: acc, SequenceNumber: seq})
		if err != nil {
			return ref.Result{}, err
		}
		for _, p := range rec.signed {
			res.SignBytes = append(res.SignBytes, base64.StdEncoding.EncodeToString(p))
		}
	}
	bz, err := amino.Marshal(tx)
	if err != nil {
		return ref.Result{}, err
	}
	res.TxBytes = base64.StdEncoding.EncodeToString(bz)
	return res, nil
}

// build calls the gnoclient builder for the vector's message type. Each
// builder takes messages of one type, so a mixed tx has no builder.
func build(cfg gnoclient.BaseTxCfg, msgs []std.Msg) (*std.Tx, string, error) {
	switch msgs[0].(type) {
	case vm.MsgCall:
		ms, ok := all[vm.MsgCall](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewCallTx(cfg, ms...)
		return tx, "", err
	case bank.MsgSend:
		ms, ok := all[bank.MsgSend](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewSendTx(cfg, ms...)
		return tx, "", err
	case vm.MsgAddPackage:
		ms, ok := all[vm.MsgAddPackage](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewAddPackageTx(cfg, ms...)
		return tx, "", err
	case vm.MsgRun:
		ms, ok := all[vm.MsgRun](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewRunTx(cfg, ms...)
		return tx, "", err
	case auth.MsgCreateSession:
		ms, ok := all[auth.MsgCreateSession](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewCreateSessionTx(cfg, ms...)
		return tx, "", err
	case auth.MsgRevokeSession:
		ms, ok := all[auth.MsgRevokeSession](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewRevokeSessionTx(cfg, ms...)
		return tx, "", err
	case auth.MsgRevokeAllSessions:
		ms, ok := all[auth.MsgRevokeAllSessions](msgs)
		if !ok {
			return nil, "gnoclient builds one message type per tx", nil
		}
		tx, err := gnoclient.NewRevokeAllSessionsTx(cfg, ms...)
		return tx, "", err
	}
	return nil, fmt.Sprintf("no gnoclient builder for %T", msgs[0]), nil
}

func all[T std.Msg](msgs []std.Msg) ([]T, bool) {
	out := make([]T, 0, len(msgs))
	for _, m := range msgs {
		t, ok := m.(T)
		if !ok {
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}

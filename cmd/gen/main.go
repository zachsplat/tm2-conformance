// Command gen builds the vector set from the hand-written cases.
//
//	go run ./cmd/gen -cases cases -out vectors/v1
//
// It writes vectors.jsonl (one vector per line), keys.json (the test keys with
// their derived addresses) and MANIFEST.json (counts and sha256 hashes, the
// values the on-chain registry records). Output is deterministic: running it
// twice gives the same bytes.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/zachsplat/tm2-conformance/internal/ref"
)

type manifest struct {
	Set        string            `json:"set"`
	Reference  string            `json:"reference"`
	Vectors    int               `json:"vectors"`
	Groups     map[string]int    `json:"groups"`
	SHA256     string            `json:"sha256"`      // of vectors.jsonl
	KeysSHA256 string            `json:"keys_sha256"` // of keys.json
	GroupHash  map[string]string `json:"group_sha256"`
}

func main() {
	casesDir := flag.String("cases", "cases", "directory of case files")
	out := flag.String("out", "vectors/v1", "output directory")
	set := flag.String("set", "tm2-tx-v1", "vector set name")
	gnoTest := flag.String("gnotest", "gno/p/signdoc/vectors_test.gno", "where to write the Gno test of the signdoc package (empty to skip)")
	flag.Parse()
	if err := run(*casesDir, *out, *set, *gnoTest); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(casesDir, out, set, gnoTest string) error {
	keys, err := ref.LoadKeys(filepath.Join(casesDir, "keys.json"))
	if err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(casesDir, "*.json"))
	if err != nil {
		return err
	}
	sort.Strings(files)

	var vectors []ref.Vector
	seen := map[string]bool{}
	for _, f := range files {
		if filepath.Base(f) == "keys.json" {
			continue
		}
		bz, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var cases []ref.Case
		if err := json.Unmarshal(bz, &cases); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		for _, c := range cases {
			if seen[c.ID] {
				return fmt.Errorf("duplicate case id %s", c.ID)
			}
			seen[c.ID] = true
			v, err := ref.Build(c, keys)
			if err != nil {
				return err
			}
			vectors = append(vectors, v)
		}
	}
	sort.Slice(vectors, func(i, j int) bool { return vectors[i].ID < vectors[j].ID })

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	var all strings.Builder
	groups := map[string]*strings.Builder{}
	m := manifest{Set: set, Reference: referenceVersion(), Groups: map[string]int{}, GroupHash: map[string]string{}}
	for _, v := range vectors {
		line, err := encode(v)
		if err != nil {
			return err
		}
		all.WriteString(line)
		if groups[v.Group] == nil {
			groups[v.Group] = &strings.Builder{}
		}
		groups[v.Group].WriteString(line)
		m.Groups[v.Group]++
	}
	m.Vectors = len(vectors)
	m.SHA256 = sum(all.String())
	for g, b := range groups {
		m.GroupHash[g] = sum(b.String())
	}

	keyOut, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	keyOut = append(keyOut, '\n')
	m.KeysSHA256 = sum(string(keyOut))

	man, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{
		"vectors.jsonl": []byte(all.String()),
		"keys.json":     keyOut,
		"MANIFEST.json": append(man, '\n'),
	} {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%d vectors in %d groups, sha256 %s\n", m.Vectors, len(m.Groups), m.SHA256)
	if gnoTest != "" {
		n, err := writeGnoTest(gnoTest, vectors, m.SHA256)
		if err != nil {
			return err
		}
		fmt.Printf("%d sign payloads written to %s\n", n, gnoTest)
	}
	return nil
}

// encode writes a vector as one JSON line, leaving <, > and & unescaped so
// the file shows the text a client is given.
func encode(v ref.Vector) (string, error) {
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return sb.String(), nil
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// referenceVersion names the gno module the reference was built with.
func referenceVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, d := range info.Deps {
		if d.Path == "github.com/gnolang/gno" {
			return d.Path + "@" + d.Version
		}
	}
	return "unknown"
}

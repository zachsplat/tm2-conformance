// Command check judges a client's results against the vector set.
//
//	go run ./cmd/check -vectors vectors/v1 -client "gno-js-client 4.0.0 (sign)" results.jsonl
//
// It prints one line per vector that did not pass and a summary, and exits 1
// when a vector diverges and is not listed in the -known file. -json writes
// the full judgement for every vector.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zachsplat/tm2-conformance/internal/ref"
)

type known struct {
	Client string `json:"client"`
	ID     string `json:"id"`
	Why    string `json:"why"`
}

type report struct {
	Client     string          `json:"client"`
	Set        string          `json:"set_sha256"`
	Counts     map[string]int  `json:"counts"`
	Judgements []ref.Judgement `json:"judgements"`
}

func main() {
	dir := flag.String("vectors", "vectors/v1", "vector set directory")
	client := flag.String("client", "", "client label, used in the report and to match -known entries")
	knownPath := flag.String("known", "", "JSON list of documented divergences that do not fail the run")
	jsonOut := flag.String("json", "", "write the full report as JSON to this file")
	flag.Parse()
	if flag.NArg() != 1 || *client == "" {
		fmt.Fprintln(os.Stderr, "usage: check -client <label> [-vectors dir] [-known file] [-json out] results.jsonl")
		os.Exit(2)
	}
	code, err := run(*dir, *client, *knownPath, *jsonOut, flag.Arg(0), os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		os.Exit(2)
	}
	os.Exit(code)
}

func run(dir, client, knownPath, jsonOut, resultsPath string, w io.Writer) (int, error) {
	keys, err := ref.LoadKeys(filepath.Join(dir, "keys.json"))
	if err != nil {
		return 0, err
	}
	vectors, err := readJSONL[ref.Vector](filepath.Join(dir, "vectors.jsonl"))
	if err != nil {
		return 0, err
	}
	results, err := readJSONL[ref.Result](resultsPath)
	if err != nil {
		return 0, err
	}
	byID := map[string]ref.Result{}
	for _, r := range results {
		byID[r.ID] = r
	}
	documented := map[string]string{}
	if knownPath != "" {
		bz, err := os.ReadFile(knownPath)
		if err != nil {
			return 0, err
		}
		var ks []known
		if err := json.Unmarshal(bz, &ks); err != nil {
			return 0, fmt.Errorf("%s: %w", knownPath, err)
		}
		for _, k := range ks {
			if k.Client == client {
				documented[k.ID] = k.Why
			}
		}
	}
	var man struct {
		SHA256 string `json:"sha256"`
	}
	if bz, err := os.ReadFile(filepath.Join(dir, "MANIFEST.json")); err == nil {
		_ = json.Unmarshal(bz, &man)
	}

	rep := report{Client: client, Set: man.SHA256, Counts: map[string]int{}}
	failed := 0
	for _, v := range vectors {
		r, ok := byID[v.ID]
		var j ref.Judgement
		if !ok {
			j = ref.Judgement{ID: v.ID, Verdict: ref.Diverge, Problems: []string{"no result from the adapter"}}
		} else {
			j = ref.Judge(v, keys, r)
		}
		rep.Judgements = append(rep.Judgements, j)
		rep.Counts[string(j.Verdict)]++
		switch j.Verdict {
		case ref.Pass:
			continue
		case ref.Skipped:
			fmt.Fprintf(w, "  skip     %-28s %s\n", j.ID, strings.Join(j.Notes, "; "))
			continue
		}
		tag := string(j.Verdict)
		if why, ok := documented[j.ID]; ok {
			tag += " (known: " + why + ")"
		} else if j.Verdict == ref.Diverge {
			failed++
		}
		fmt.Fprintf(w, "  %-8s %-28s\n", j.Verdict, j.ID)
		for _, p := range j.Problems {
			fmt.Fprintf(w, "           - %s\n", p)
		}
		if tag != string(j.Verdict) {
			fmt.Fprintf(w, "           %s\n", tag)
		}
	}
	verdicts := make([]string, 0, len(rep.Counts))
	for k := range rep.Counts {
		verdicts = append(verdicts, k)
	}
	sort.Strings(verdicts)
	parts := []string{}
	for _, k := range verdicts {
		parts = append(parts, fmt.Sprintf("%s %d", k, rep.Counts[k]))
	}
	fmt.Fprintf(w, "%s: %d vectors: %s\n", client, len(vectors), strings.Join(parts, ", "))

	if jsonOut != "" {
		bz, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(jsonOut, append(bz, '\n'), 0o644); err != nil {
			return 0, err
		}
	}
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}

func readJSONL[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		if len(strings.TrimSpace(sc.Text())) == 0 {
			continue
		}
		var t T
		if err := json.Unmarshal(sc.Bytes(), &t); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		out = append(out, t)
	}
	return out, sc.Err()
}

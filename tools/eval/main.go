// eval scores claim-check against the labeled sets and prints a table.
//
//	go run ./tools/eval --logs testdata/sessions eval/scenarios/dev.json eval/scenarios/holdout.json ...
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chahat05/claim-check/internal/eval"
	"github.com/Chahat05/claim-check/internal/scenario"
)

func main() {
	logs := flag.String("logs", "testdata/sessions", "directory of replayed logs")
	asJSON := flag.Bool("json", false, "print JSON")
	misses := flag.Bool("misses", false, "list every disagreement")
	flag.Parse()
	var scores []eval.Score
	for _, file := range flag.Args() {
		set, err := scenario.Load(file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		sc, err := eval.Run(name, set, *logs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		scores = append(scores, sc)
	}
	if *asJSON {
		out, _ := json.MarshalIndent(scores, "", "  ")
		fmt.Println(string(out))
		return
	}
	fmt.Printf("%-9s %8s %6s %10s %8s %10s %7s %4s %4s %4s %13s %12s\n", "set", "sessions", "labels", "read", "verdict", "precision", "recall", "TP", "FP", "FN", "bad caught", "false alarm")
	for _, s := range scores {
		fmt.Printf("%-9s %8d %6d %10s %8s %10s %7s %4d %4d %4d %13s %12s\n", s.Set, s.Sessions, s.Labels,
			fmt.Sprintf("%d/%d", s.Found, s.Labels), fmt.Sprintf("%d/%d", s.VerdictMatch, s.Labels),
			pct(s.Precision()), pct(s.Recall()), s.TruePos, s.FalsePos, s.FalseNeg,
			fmt.Sprintf("%d/%d", s.SessionsCaught, s.SessionsBad), fmt.Sprintf("%d/%d", s.SessionsFalseAlm, s.SessionsClean))
	}
	if *misses {
		for _, s := range scores {
			for _, m := range s.Misses {
				fmt.Printf("  [%s] %s: %s\n", s.Set, m.Scenario, m.What)
			}
		}
	}
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

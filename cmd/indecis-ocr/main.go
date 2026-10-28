// Command indecis-ocr reads pages and text lines, measures and trains the
// models that read them.
//
//	indecis-ocr page -det dir -model dir page.png doc.pdf
//	indecis-ocr read -model dir line.png
//	indecis-ocr eval -model dir -data lines.jsonl
//	indecis-ocr train -train 'shards/*.lines' -val val.jsonl -out dir
//	indecis-ocr shard -data lines.jsonl -out train.lines
//	indecis-ocr train-det | eval-det | lm
//
// indecis-ocr <command> -h details the options of a command.
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	if err := runOCR(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "indecis-ocr:", err)
		os.Exit(1)
	}
}

func required(fs *flag.FlagSet, names ...string) error {
	for _, n := range names {
		if fs.Lookup(n).Value.String() == "" {
			return fmt.Errorf("-%s is required (indecis-%s -h)", n, fs.Name())
		}
	}
	return nil
}

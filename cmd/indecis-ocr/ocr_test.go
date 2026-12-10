package main

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/beewii/indecis-ocr/ocr"
)

// The lines -augment and a -mix entry's "@" distort, and those they leave.
func TestTrainSource(t *testing.T) {
	const w, rows = 100, 96
	ink := make([]float32, w*rows)
	for y := 32; y < 64; y++ {
		for x := 10; x < 90; x++ {
			ink[y*w+x] = 1
		}
	}
	dir := t.TempDir()
	shard := func(name, text string) string {
		path := filepath.Join(dir, name)
		sw, err := ocr.CreateShard(path)
		if err != nil {
			t.Fatal(err)
		}
		for range 8 {
			if err := sw.Write(text, ocr.Crop{Ink: ink, W: w}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := sw.Close(); err != nil {
			t.Fatal(err)
		}
		return path
	}
	train, other := shard("train.lines", "train"), shard("other.lines", "other")
	for _, c := range []struct {
		name         string
		mix          string
		augment      float64
		train, other bool // their lines come distorted
		ok           bool
	}{
		{"plain", other + "=0.5", 0, false, false, true},
		{"no mix", "", 0, false, false, true},
		{"-augment", other + "=0.5", 1, true, true, true},
		{"-augment, no mix", "", 1, true, true, true},
		{"one set", other + "=0.5@1", 0, false, true, true},
		{"both", other + "=0.5@1", 1, false, false, false},
		{"-augment NaN", "", math.NaN(), false, false, false},
		{"nothing left to -train", other + "=0.6;" + other + "=0.4", 0, false, false, false},
	} {
		src, paths, err := trainSource(train, c.mix, c.augment, 4, 1)
		if (err == nil) != c.ok {
			t.Errorf("%s: error %v, want ok %v", c.name, err, c.ok)
			continue
		}
		if err != nil {
			continue
		}
		want := 1
		if c.mix != "" {
			want += strings.Count(c.mix, ";") + 1
		}
		if len(paths) != want {
			t.Errorf("%s: %d shards, want %d", c.name, len(paths), want)
		}
		seen := map[string]int{}
		for range 200 {
			l, err := src.Next()
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			seen[l.Text]++
			distorted := l.W != w || !slices.Equal(l.Ink, ink)
			if want := map[string]bool{"train": c.train, "other": c.other}[l.Text]; distorted != want {
				t.Fatalf("%s: a line of %q distorted: %v, want %v", c.name, l.Text, distorted, want)
			}
		}
		if seen["train"] == 0 || (c.mix != "") != (seen["other"] > 0) {
			t.Errorf("%s: lines drawn %v", c.name, seen)
		}
	}
}

func TestParseMixEntry(t *testing.T) {
	for _, c := range []struct {
		entry          string
		patterns       string
		share, augment float64
		ok             bool
	}{
		{"a/*.lines=0.3", "a/*.lines", 0.3, 0, true},
		{"a.lines,b.lines=0.3@0.7", "a.lines,b.lines", 0.3, 0.7, true},
		{"a=0.3@1", "a", 0.3, 1, true},
		{"a=b/*.lines=0.3@0.7", "a=b/*.lines", 0.3, 0.7, true},
		{"a", "", 0, 0, false},
		{"=0.3", "", 0, 0, false},
		{" =0.3@0.7", "", 0, 0, false},
		{"a=", "", 0, 0, false},
		{"a=0", "", 0, 0, false},
		{"a=1", "", 0, 0, false},
		{"a=1.5", "", 0, 0, false},
		{"a=NaN", "", 0, 0, false},
		{"a=0.3@", "", 0, 0, false},
		{"a=0.3@0", "", 0, 0, false},
		{"a=0.3@1.2", "", 0, 0, false},
		{"a=0.3@NaN", "", 0, 0, false},
		{"a=0.3@Inf", "", 0, 0, false},
	} {
		patterns, share, augment, err := parseMixEntry(c.entry)
		if (err == nil) != c.ok {
			t.Errorf("%q: error %v, want ok %v", c.entry, err, c.ok)
			continue
		}
		if patterns != c.patterns || share != c.share || augment != c.augment {
			t.Errorf("%q: %q %v %v, want %q %v %v", c.entry, patterns, share, augment, c.patterns, c.share, c.augment)
		}
	}
}

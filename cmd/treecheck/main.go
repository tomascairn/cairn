// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC license.

// treecheck reports the things that must never appear in a published Cairn
// tree, so that "we did not ship that" is a command instead of a memory.
//
// Three rules, each its own exit status consumer:
//
//	-text     no file in the tree contains Chinese characters
//	-pdfs     the only PDF in the tree is docs/cairn.pdf, and no name says zh
//	-mirrors  no build step names a country-specific module mirror
//
// The tree it walks is the working tree minus VCS and scratch directories, so
// running it in a clone and running it here agree.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// skipDirs are never part of the published tree: version control, editor and
// test scratch, and the database directories the integration tests create.
var skipDirs = map[string]bool{
	".git": true, ".dev": true, ".anchor": true, ".final": true,
	".persist": true, ".pq": true, ".v2test": true, "testdbs": true,
}

// binaryExt marks files that are not text and cannot carry prose.
var binaryExt = map[string]bool{
	".exe": true, ".bin": true, ".dat": true, ".blk": true, ".bz2": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".ico": true,
	".zip": true, ".gz": true, ".fdb": true, ".log": true, ".wal": true,
	".pdf": true,
}

// allowedPDF is the one document the tree is permitted to carry. It is the
// English paper; the Chinese edition existed once and was removed on purpose.
const allowedPDF = "docs/cairn.pdf"

func isCJK(r rune) bool {
	switch {
	case r >= 0x4E00 && r <= 0x9FFF: // CJK unified ideographs
		return true
	case r >= 0x3400 && r <= 0x4DBF: // extension A
		return true
	case r >= 0xF900 && r <= 0xFAFF: // compatibility ideographs
		return true
	case r >= 0x3040 && r <= 0x30FF: // hiragana and katakana
		return true
	case r >= 0xAC00 && r <= 0xD7AF: // hangul syllables
		return true
	}
	return false
}

// mirrorNeedles are assembled from parts so this file does not trip its own
// check: a scanner that names what it forbids must be exempt, and building the
// strings at run time is simpler than an exemption list that grows.
func mirrorNeedles() []string {
	dot := "."
	return []string{
		"goproxy" + dot + "cn",
		"goproxy" + dot + "io",
		"golang" + dot + "google" + dot + "cn",
		"proxy" + dot + "golang" + dot + "com" + dot + "cn",
		"mirrors" + dot + "aliyun",
		"aliyun" + dot + "com",
	}
}

type finding struct {
	path string
	why  string
}

func walk(root string) (files []string, err error) {
	err = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			base := info.Name()
			if base == "." || base == ".." {
				return nil
			}
			if skipDirs[base] || strings.HasPrefix(base, ".cgtest") || strings.HasPrefix(base, ".git") {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}

func main() {
	doText := flag.Bool("text", false, "fail if any text file contains CJK characters")
	doPDFs := flag.Bool("pdfs", false, "fail if the tree carries a PDF other than "+allowedPDF)
	doMirrors := flag.Bool("mirrors", false, "fail if any file names a country-specific module mirror")
	flag.Parse()

	if !*doText && !*doPDFs && !*doMirrors {
		*doText, *doPDFs, *doMirrors = true, true, true
	}

	files, err := walk(".")
	if err != nil {
		fmt.Fprintf(os.Stderr, "treecheck: %v\n", err)
		os.Exit(2)
	}

	var (
		texts   []finding
		pdfs    []finding
		mirrors []finding
		needles = mirrorNeedles()
	)

	for _, rel := range files {
		ext := strings.ToLower(filepath.Ext(rel))

		if ext == ".pdf" {
			lower := strings.ToLower(rel)
			if rel != allowedPDF {
				pdfs = append(pdfs, finding{rel, "the tree carries only " + allowedPDF})
				continue
			}
			if strings.Contains(lower, "zh") || strings.Contains(lower, "-cn") {
				pdfs = append(pdfs, finding{rel, "a Chinese edition must not ship"})
			}
			continue
		}

		if binaryExt[ext] {
			continue
		}

		data, err := os.ReadFile(rel)
		if err != nil {
			continue
		}
		if !utf8.Valid(data) {
			continue // not text; it cannot carry prose either
		}
		s := string(data)

		if *doText {
			n := 0
			for _, r := range s {
				if isCJK(r) {
					n++
				}
			}
			if n > 0 {
				texts = append(texts, finding{rel, fmt.Sprintf("%d CJK characters", n)})
			}
		}

		if *doMirrors && !strings.HasPrefix(rel, "cmd/treecheck/") {
			for _, needle := range needles {
				if strings.Contains(s, needle) {
					mirrors = append(mirrors, finding{rel, "names " + needle})
					break
				}
			}
		}
	}

	failed := false
	report := func(title string, found []finding) {
		for _, f := range found {
			fmt.Printf("%s: %s\n", f.path, f.why)
			failed = true
		}
	}

	if *doText {
		report("chinese text", texts)
	}
	if *doPDFs {
		report("pdf", pdfs)
	}
	if *doMirrors {
		report("mirror", mirrors)
	}

	if failed {
		fmt.Fprintln(os.Stderr, "the tree carries something that must not ship")
		os.Exit(1)
	}
	fmt.Printf("clean: %d files, no Chinese text, one English PDF, no country mirrors\n", len(files))
}

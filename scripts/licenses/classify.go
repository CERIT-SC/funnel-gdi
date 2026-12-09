package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// unknownLicense is the license of a component whose license is not
// recognized. The policy does not allow it.
const unknownLicense = "UNKNOWN"

// licenseFileName matches the names of license files: LICENSE, LICENCE,
// COPYING and UNLICENSE, also with a suffix such as LICENSE.txt, LICENSE-MIT
// or LICENSE.libyaml.
var licenseFileName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|unlicense)([-._].*)?$`)

// codeExt are extensions of source files that are not license files even if
// their name matches licenseFileName, e.g. license.go.
var codeExt = map[string]bool{".go": true, ".js": true, ".cjs": true, ".mjs": true, ".ts": true, ".json": true}

// textMarker recognizes a license by phrases from its text. All phrases must
// occur in the text, which is lowercased and with whitespace collapsed.
type textMarker struct {
	license string
	phrases []string
}

// markers recognize the licenses that the policy allows. A file may contain
// several licenses, e.g. a license and the notice of a bundled library.
var markers = []textMarker{
	{"Apache-2.0", []string{"apache license", "version 2.0"}},
	{"MIT", []string{"permission is hereby granted, free of charge, to any person obtaining a copy"}},
	{"ISC", []string{"permission to use, copy, modify, and/or distribute this software for any purpose"}},
	{"ISC", []string{"permission to use, copy, modify, and distribute this software for any purpose with or without fee"}},
	{"MPL-2.0", []string{"mozilla public license", "2.0"}},
	{"Unlicense", []string{"this is free and unencumbered software released into the public domain"}},
	{"CC0-1.0", []string{"cc0 1.0 universal"}},
}

// copyleftMarkers recognize copyleft licenses. They are only checked when no
// other license is found, because other licenses mention them, e.g. the
// MPL-2.0 names the GNU licenses as secondary licenses.
var copyleftMarkers = []textMarker{
	{"AGPL", []string{"gnu affero general public license"}},
	{"LGPL", []string{"gnu lesser general public license"}},
	{"LGPL", []string{"gnu library general public license"}},
	{"GPL", []string{"gnu general public license"}},
}

var bsdClause = "redistribution and use in source and binary forms"

// bsd3Phrases are phrases of the third clause of the BSD-3-Clause license
// ("Neither the name of ... nor the names of its contributors ...").
var bsd3Phrases = []string{"neither the name", "names of its contributors", "name of the copyright holder nor"}

// classifyText returns the licenses found in a license text, in the order of
// the markers, or nil if none is recognized.
func classifyText(text string) []string {
	t := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	var found []string
	for _, m := range markers {
		if containsAll(t, m.phrases) {
			found = append(found, m.license)
		}
	}
	if strings.Contains(t, bsdClause) {
		bsd := "BSD-2-Clause"
		for _, p := range bsd3Phrases {
			if strings.Contains(t, p) {
				bsd = "BSD-3-Clause"
			}
		}
		found = append(found, bsd)
	}
	if len(found) > 0 {
		return found
	}
	for _, m := range copyleftMarkers {
		if containsAll(t, m.phrases) {
			return []string{m.license}
		}
	}
	return nil
}

func containsAll(text string, phrases []string) bool {
	for _, p := range phrases {
		if !strings.Contains(text, p) {
			return false
		}
	}
	return true
}

// licenseOfDir returns the license expression of the license files in a
// directory: the licenses found in all of them, sorted and joined with AND.
// It returns unknownLicense when there is no license file or a license file
// is not recognized.
func licenseOfDir(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	set := map[string]bool{}
	files := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !licenseFileName.MatchString(name) || codeExt[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		files++
		found := classifyText(string(data))
		if found == nil {
			return unknownLicense, nil
		}
		for _, l := range found {
			set[l] = true
		}
	}
	if files == 0 {
		return unknownLicense, nil
	}
	return joinAnd(set), nil
}

// joinAnd joins a set of licenses into an expression, sorted.
func joinAnd(set map[string]bool) string {
	list := make([]string, 0, len(set))
	for l := range set {
		list = append(list, l)
	}
	sort.Strings(list)
	return strings.Join(list, " AND ")
}

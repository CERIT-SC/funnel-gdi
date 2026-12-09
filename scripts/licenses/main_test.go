package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// License texts, shortened to the phrases that identify them.
const (
	mitText = `Copyright (c) 2020 Someone

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction.`
	apacheText = `                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/`
	bsd3Text = `Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:
   * Neither the name of Google Inc. nor the names of its
contributors may be used to endorse or promote products.`
	bsd2Text = `Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:
1. Redistributions of source code must retain the above copyright notice.`
	iscText = `Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted.`
	iscOldText = `Permission to use, copy, modify, and distribute this software for any
purpose with or without fee is hereby granted.`
	mplText = `Mozilla Public License Version 2.0
==================================
10.4. Distribution: GNU General Public License, GNU Lesser General Public License`
	unlicenseText = `This is free and unencumbered software released into the public domain.`
	cc0Text       = `Creative Commons Legal Code

CC0 1.0 Universal`
	gplText = `                    GNU GENERAL PUBLIC LICENSE
                       Version 3, 29 June 2007`
	lgplText = `                   GNU LESSER GENERAL PUBLIC LICENSE
                       Version 3, 29 June 2007
 This version of the GNU Lesser General Public License incorporates the
GNU General Public License.`
	lgpl2Text = `GNU LIBRARY GENERAL PUBLIC LICENSE Version 2, June 1991`
	agplText  = `GNU AFFERO GENERAL PUBLIC LICENSE Version 3, 19 November 2007
GNU General Public License`
)

// writeFiles creates files (path relative to dir -> content) in dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClassifyText(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"MIT", mitText, "MIT"},
		{"Apache", apacheText, "Apache-2.0"},
		{"BSD-3", bsd3Text, "BSD-3-Clause"},
		{"BSD-2", bsd2Text, "BSD-2-Clause"},
		{"ISC", iscText, "ISC"},
		{"ISC old wording", iscOldText, "ISC"},
		{"MPL mentions GNU licenses", mplText, "MPL-2.0"},
		{"Unlicense", unlicenseText, "Unlicense"},
		{"CC0", cc0Text, "CC0-1.0"},
		{"GPL", gplText, "GPL"},
		{"LGPL mentions GPL", lgplText, "LGPL"},
		{"LGPL-2.0", lgpl2Text, "LGPL"},
		{"AGPL mentions GPL", agplText, "AGPL"},
		{"Apache with a bundled MIT library", apacheText + "\n\n" + mitText, "Apache-2.0,MIT"},
		{"MIT or GPL: copyleft not reported", mitText + "\n" + gplText, "MIT"},
		{"unknown", "All rights reserved.", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(classifyText(tt.text), ",")
			if got != tt.want {
				t.Errorf("classifyText = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLicenseOfDir(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"one file", map[string]string{"LICENSE": mitText, "main.go": "package x"}, "MIT"},
		{"several files", map[string]string{
			"LICENSE": apacheText, "LICENSE.libyaml": mitText, "COPYING-BSD": bsd3Text, "licence.txt": mitText,
		}, "Apache-2.0 AND BSD-3-Clause AND MIT"},
		{"code files named license are ignored", map[string]string{
			"LICENSE": mitText, "license.go": "package x", "license.js": "x", "LICENSE.json": "{}",
		}, "MIT"},
		{"directory named license is ignored", map[string]string{"license/x.txt": "x", "UNLICENSE": unlicenseText}, "Unlicense"},
		{"no license file", map[string]string{"README.md": mitText}, unknownLicense},
		{"one file not recognized", map[string]string{"LICENSE": mitText, "LICENSE.other": "All rights reserved."}, unknownLicense},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tt.files)
			got, err := licenseOfDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("licenseOfDir = %q, want %q", got, tt.want)
			}
		})
	}

	if _, err := licenseOfDir(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("licenseOfDir of a missing directory: want an error")
	}
}

func TestEvaluate(t *testing.T) {
	tests := []struct {
		expr string
		want category
	}{
		{"MIT", permissive},
		{"Apache-2.0", permissive},
		{"MPL-2.0", weakCopyleft},
		{"GPL-3.0-only", notAllowed},
		{unknownLicense, notAllowed},
		{"MIT OR GPL-3.0-only", permissive},
		{"GPL-3.0-only OR MPL-2.0", weakCopyleft},
		{"MIT AND MPL-2.0", weakCopyleft},
		{"MIT AND GPL-2.0", notAllowed},
		{"(MIT OR Apache-2.0) AND BSD-3-Clause", permissive},
		{"(MIT AND (LGPL-2.1 OR ISC))", permissive},
		{"mit or Apache-2.0", permissive},
		{"Apache-2.0 WITH LLVM-exception", permissive},
		{"GPL-2.0 WITH Classpath-exception-2.0", notAllowed},
		{"", notAllowed},
		{"MIT AND", notAllowed},
		{"OR MIT", notAllowed},
		{"(MIT", notAllowed},
		{"MIT)", notAllowed},
		{"MIT ISC", notAllowed},
		{"MIT WITH", notAllowed},
		{"MIT WITH )", notAllowed},
		{"()", notAllowed},
	}
	for _, tt := range tests {
		if got := evaluate(tt.expr); got != tt.want {
			t.Errorf("evaluate(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestCategoryString(t *testing.T) {
	for c, want := range map[category]string{
		permissive: "Permissive", weakCopyleft: "Weak copyleft (file-level)", notAllowed: "Not allowed",
	} {
		if got := c.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", c, got, want)
		}
	}
}

func TestAllowedLicenses(t *testing.T) {
	if got := strings.Join(allowedLicenses(weakCopyleft), ","); got != "MPL-2.0" {
		t.Errorf("weak copyleft licenses = %q", got)
	}
	for _, l := range allowedLicenses(permissive) {
		if policy[l] != permissive {
			t.Errorf("%s is not permissive", l)
		}
	}
}

// goListOutput returns go list -json=Module output for packages of modules.
func goListOutput(t *testing.T, modules ...*goModule) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, m := range modules {
		data, err := json.Marshal(struct{ Module *goModule }{m})
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func TestGoModules(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a/LICENSE":        mitText,
		"b/LICENSE":        apacheText,
		"b-fork/LICENSE":   bsd3Text,
		"arm-only/COPYING": iscText,
	})
	a := &goModule{Path: "example.com/a", Version: "v1.0.0", Dir: filepath.Join(dir, "a")}
	b := &goModule{Path: "example.com/b", Version: "v2.0.0", Dir: filepath.Join(dir, "b"),
		Replace: &goModule{Path: "example.com/b-fork", Version: "v2.0.1", Dir: filepath.Join(dir, "b-fork")}}
	armOnly := &goModule{Path: "example.com/arm", Version: "v0.1.0", Dir: filepath.Join(dir, "arm-only")}
	main := &goModule{Path: "example.com/main", Main: true, Dir: dir}

	list := func(_ string, p platform) ([]byte, error) {
		if p.goarch == "arm64" {
			return goListOutput(t, nil, armOnly, a), nil
		}
		return goListOutput(t, nil, main, b, a, a), nil
	}
	got, err := goModules(".", platforms, list)
	if err != nil {
		t.Fatal(err)
	}
	want := []component{
		{"example.com/a", "v1.0.0", "MIT"},
		{"example.com/arm", "v0.1.0", "ISC"},
		{"example.com/b", "example.com/b-fork v2.0.1", "BSD-3-Clause"},
	}
	if !equalComponents(got, want) {
		t.Errorf("goModules = %v, want %v", got, want)
	}
}

func TestGoModulesErrors(t *testing.T) {
	tests := []struct {
		name string
		list goListFunc
	}{
		{"go list fails", func(string, platform) ([]byte, error) { return nil, errors.New("boom") }},
		{"invalid output", func(string, platform) ([]byte, error) { return []byte("{"), nil }},
		{"module without directory", func(string, platform) ([]byte, error) {
			return goListOutput(t, &goModule{Path: "example.com/x", Version: "v1"}), nil
		}},
		{"missing directory", func(string, platform) ([]byte, error) {
			return goListOutput(t, &goModule{Path: "example.com/x", Version: "v1", Dir: filepath.Join(t.TempDir(), "gone")}), nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := goModules(".", platforms, tt.list); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestRunGoList(t *testing.T) {
	out, err := runGoList("testdata/gomod", platform{"linux", "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := goModules("testdata/gomod", platforms, func(string, platform) ([]byte, error) { return out, nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("a module without dependencies has third-party modules: %v", got)
	}

	if _, err := runGoList(filepath.Join(t.TempDir(), "missing"), platform{"linux", "amd64"}); err == nil {
		t.Error("go list in a missing directory: want an error")
	}
}

func equalComponents(a, b []component) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

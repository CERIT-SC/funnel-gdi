package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testLock is a package-lock.json in which the root depends on a (runtime)
// and react-scripts (build tool). a needs its own version of b (nested), a
// peer c and an optional peer d; c has an optional dependency that is not
// installed; f gets its license from the lockfile and g from its license
// file.
const testLock = `{
  "name": "webdash",
  "lockfileVersion": 3,
  "packages": {
    "": {"dependencies": {"a": "^1", "react-scripts": "^5", "f": "^1", "g": "^1"}},
    "node_modules/a": {
      "version": "1.0.0",
      "dependencies": {"b": "^2"},
      "peerDependencies": {"c": "*", "d": "*"},
      "peerDependenciesMeta": {"d": {"optional": true}}
    },
    "node_modules/a/node_modules/b": {"version": "2.0.0"},
    "node_modules/b": {"version": "1.0.0"},
    "node_modules/c": {"version": "3.0.0", "optionalDependencies": {"fsevents": "*"}},
    "node_modules/d": {"version": "4.0.0"},
    "node_modules/f": {"version": "1.0.0", "license": "BSD-2-Clause"},
    "node_modules/g": {"version": "1.0.0"},
    "node_modules/react-scripts": {"version": "5.0.1", "dependencies": {"d": "*"}}
  }
}`

// testInstalled are the installed packages of testLock.
var testInstalled = map[string]string{
	"node_modules/a/package.json":                `{"license": "MIT"}`,
	"node_modules/a/node_modules/b/package.json": `{"license": {"type": "ISC"}}`,
	"node_modules/b/package.json":                `{"license": "GPL-3.0"}`,
	"node_modules/c/package.json":                `{"licenses": [{"type": "MIT"}, {"type": "Apache-2.0"}]}`,
	"node_modules/d/package.json":                `{"license": "GPL-3.0"}`,
	"node_modules/f/package.json":                `{}`,
	"node_modules/g/package.json":                `{"license": 42}`,
	"node_modules/g/LICENSE":                     unlicenseText,
	"node_modules/react-scripts/package.json":    `{"license": "MIT"}`,
}

func TestNpmPackages(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"package-lock.json": testLock})
	writeFiles(t, filepath.Join(dir, "installed"), testInstalled)

	got, err := npmPackages(filepath.Join(dir, "package-lock.json"), filepath.Join(dir, "installed"))
	if err != nil {
		t.Fatal(err)
	}
	want := []component{
		{"a", "1.0.0", "MIT"},
		{"b", "2.0.0", "ISC"},
		{"c", "3.0.0", "MIT OR Apache-2.0"},
		{"f", "1.0.0", "BSD-2-Clause"},
		{"g", "1.0.0", "Unlicense"},
	}
	if !equalComponents(got, want) {
		t.Errorf("npmPackages = %v, want %v", got, want)
	}
}

func TestNpmPackagesErrors(t *testing.T) {
	tests := []struct {
		name      string
		lock      string
		installed map[string]string
		want      string
	}{
		{"invalid lockfile", "{", testInstalled, "package-lock.json"},
		{"lockfile version 1", `{"lockfileVersion": 1, "packages": {"": {}}}`, testInstalled, "lockfileVersion"},
		{"no root package", `{"lockfileVersion": 3, "packages": {}}`, testInstalled, "lockfileVersion"},
		{"not installed", testLock, nil, "make licenses"},
		{"package missing", testLock, map[string]string{"node_modules/a/package.json": `{}`}, "make licenses"},
		{"invalid package.json", testLock, map[string]string{"node_modules/a/package.json": `{`}, "package.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"package-lock.json": tt.lock})
			installed := filepath.Join(dir, "installed")
			writeFiles(t, installed, tt.installed)
			_, err := npmPackages(filepath.Join(dir, "package-lock.json"), installed)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}

	if _, err := npmPackages(filepath.Join(t.TempDir(), "missing.json"), t.TempDir()); err == nil {
		t.Error("missing lockfile: want an error")
	}
}

func TestResolveNpm(t *testing.T) {
	packages := map[string]lockPackage{
		"node_modules/x":                                      {},
		"node_modules/@scope/y":                               {},
		"node_modules/@scope/y/node_modules/x":                {},
		"node_modules/@scope/y/node_modules/z":                {},
		"node_modules/@scope/y/node_modules/z/node_modules/w": {},
	}
	tests := []struct{ from, name, want string }{
		{"", "x", "node_modules/x"},
		{"", "@scope/y", "node_modules/@scope/y"},
		{"node_modules/@scope/y", "x", "node_modules/@scope/y/node_modules/x"},
		{"node_modules/@scope/y/node_modules/z", "x", "node_modules/@scope/y/node_modules/x"},
		{"node_modules/@scope/y/node_modules/z/node_modules/w", "x", "node_modules/@scope/y/node_modules/x"},
		{"node_modules/x", "@scope/y", "node_modules/@scope/y"},
		{"node_modules/x", "missing", ""},
	}
	for _, tt := range tests {
		if got := resolveNpm(packages, tt.from, tt.name); got != tt.want {
			t.Errorf("resolveNpm(%q, %q) = %q, want %q", tt.from, tt.name, got, tt.want)
		}
	}
}

func TestSummary(t *testing.T) {
	goMods := []component{
		{"example.com/a", "v1", "MIT"},
		{"example.com/b", "v1", "MPL-2.0"},
		{"example.com/c", "v1", "Apache-2.0"},
		{"example.com/d", "v1", "MIT"},
	}
	npmPkgs := []component{
		{"x", "1.0.0", "MIT"},
		{"y", "1.0.0", "GPL-3.0 | odd"},
	}
	s := newSummary(goMods, npmPkgs)
	if len(s.Conditional) != 1 || s.Conditional[0].Name != "example.com/b" {
		t.Errorf("Conditional = %v", s.Conditional)
	}
	if len(s.Violations) != 1 || s.Violations[0].Name != "y" {
		t.Errorf("Violations = %v", s.Violations)
	}
	if first := s.Licenses[0]; first.License != "MIT" || first.Go != 2 || first.NPM != 1 {
		t.Errorf("most used license = %+v", first)
	}

	var buf bytes.Buffer
	if err := s.render(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"**Not compliant.** 1 of 4 Go modules",
		"## Components with conditions\n\n| Component | Version | License |\n|---|---|---|\n| `example.com/b` | v1 | MPL-2.0 |",
		"## Components that are not allowed",
		"| `y` | 1.0.0 | GPL-3.0 \\| odd |",
		"| MIT | Permissive | 2 | 1 |",
		"`react-app-rewired`, `react-scripts`",
		"--format '{{ json .SBOM }}'",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary lacks %q:\n%s", want, out)
		}
	}

	buf.Reset()
	if err := newSummary(goMods[:1], nil).render(&buf); err != nil {
		t.Fatal(err)
	}
	out = buf.String()
	if !strings.Contains(out, "**All licenses are allowed by the policy.** The 1 Go modules") ||
		strings.Contains(out, "Components with conditions") || strings.Contains(out, "not allowed\n") {
		t.Errorf("summary of an allowed component:\n%s", out)
	}
}

// testRepo creates a repository with a Go module without dependencies and a
// web dashboard with the given npm packages installed, and returns its path.
func testRepo(t *testing.T, aLicense string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":                    "module example.com/repo\n\ngo 1.21\n",
		"main.go":                   "package main\n\nfunc main() {}\n",
		"webdash/package-lock.json": `{"lockfileVersion": 3, "packages": {"": {"dependencies": {"a": "1"}}, "node_modules/a": {"version": "1.0.0"}}}`,
		"build/licenses/webdash/node_modules/a/package.json": `{"license": "` + aLicense + `"}`,
	})
	return dir
}

func runTool(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestRun(t *testing.T) {
	dir := testRepo(t, "MIT")
	summary := filepath.Join(dir, "licenses.md")

	// -check before the summary exists: out of date.
	if code, _, stderr := runTool(t, "-dir", dir, "-o", "licenses.md", "-check"); code != 1 || !strings.Contains(stderr, "out of date") {
		t.Fatalf("check without summary: exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(summary); err == nil {
		t.Fatal("-check wrote the summary")
	}

	code, stdout, stderr := runTool(t, "-dir", dir, "-o", "licenses.md")
	if code != 0 || !strings.Contains(stdout, "0 Go modules, 1 npm packages, 0 with a license") {
		t.Fatalf("write: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	data, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "| `a` | 1.0.0 | MIT |") {
		t.Errorf("summary lacks the npm package:\n%s", data)
	}

	if code, _, stderr := runTool(t, "-dir", dir, "-o", summary, "-check"); code != 0 {
		t.Errorf("check of a current summary: exit %d, stderr %q", code, stderr)
	}

	if err := os.WriteFile(summary, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runTool(t, "-dir", dir, "-o", summary, "-check"); code != 1 {
		t.Errorf("check of a changed summary: exit %d, want 1", code)
	}
}

func TestRunNotAllowed(t *testing.T) {
	dir := testRepo(t, "GPL-3.0-only")
	code, _, stderr := runTool(t, "-dir", dir, "-o", "licenses.md")
	if code != 1 || !strings.Contains(stderr, "a 1.0.0: license GPL-3.0-only is not allowed") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	// The summary is still written, so it shows the problem.
	if _, err := os.Stat(filepath.Join(dir, "licenses.md")); err != nil {
		t.Error(err)
	}
}

func TestRunErrors(t *testing.T) {
	dir := testRepo(t, "MIT")
	tests := []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"-nope"}},
		{"extra argument", []string{"-dir", dir, "extra"}},
		{"not a Go module", []string{"-dir", t.TempDir()}},
		{"npm packages not installed", []string{"-dir", dir, "-npm", filepath.Join(dir, "missing")}},
		{"summary not writable", []string{"-dir", dir, "-o", filepath.Join(dir, "missing", "licenses.md")}},
		{"summary not readable", []string{"-dir", dir, "-o", dir, "-check"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, _ := runTool(t, tt.args...); code != 2 {
				t.Errorf("exit %d, want 2", code)
			}
		})
	}
}

// Command licenses assesses the licenses of the third-party code that
// funnel-gdi distributes and writes the license compliance summary of the
// documentation (website/content/gdi/licenses.md).
//
// The third-party code funnel-gdi distributes is
//
//   - the Go modules linked into the funnel binary for linux/amd64 and
//     linux/arm64, the platforms of the release image, and
//   - the npm packages bundled into the web dashboard: the dependencies in
//     webdash/package.json and the packages they need at run time, without
//     the build tools (see buildOnly).
//
// Every license is checked against the license policy (policy.go).
//
// Usage:
//
//	make licenses
//	go run ./scripts/licenses [-check] [-o FILE] [-npm DIR] [-dir DIR]
//
// The licenses of npm packages are read from the installed packages, because
// webdash/package-lock.json lacks them for some packages. -npm names the
// directory where webdash/package.json and webdash/package-lock.json were
// installed with "npm ci --legacy-peer-deps --ignore-scripts"; make licenses
// does this in build/licenses/webdash, so webdash/ itself is not changed.
//
// Without -check the summary is written to FILE. With -check nothing is
// written, and the command fails when FILE differs from the summary it would
// write: run make licenses and commit the result.
//
// Exit codes: 0 ok, 1 a license is not allowed by the policy or (with -check)
// the summary is out of date, 2 invalid input or another error.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// platforms are the platforms of the release image (.github/workflows/git-tag.yaml).
var platforms = []platform{{"linux", "amd64"}, {"linux", "arm64"}}

// component is one third-party Go module or npm package.
type component struct {
	Name    string
	Version string
	License string // SPDX license expression, or UNKNOWN
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("licenses", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "fail when the summary file is out of date instead of writing it")
	out := fs.String("o", "website/content/gdi/licenses.md", "summary file (relative to -dir)")
	npmDir := fs.String("npm", "build/licenses/webdash", "directory with the installed web dashboard packages (relative to -dir)")
	dir := fs.String("dir", ".", "root of the funnel-gdi repository")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "licenses:", err)
		return 2
	}
	if fs.NArg() > 0 {
		return fail(fmt.Errorf("unexpected arguments: %v", fs.Args()))
	}

	// Relative paths are relative to the repository.
	inRepo := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(*dir, p)
	}

	goMods, err := goModules(*dir, platforms, runGoList)
	if err != nil {
		return fail(err)
	}
	npmPkgs, err := npmPackages(filepath.Join(*dir, "webdash", "package-lock.json"), inRepo(*npmDir))
	if err != nil {
		return fail(err)
	}

	s := newSummary(goMods, npmPkgs)
	var buf bytes.Buffer
	if err := s.render(&buf); err != nil {
		return fail(err)
	}

	path := inRepo(*out)
	code := 0
	if *check {
		current, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		if !bytes.Equal(current, buf.Bytes()) {
			fmt.Fprintf(stderr, "licenses: %s is out of date: run \"make licenses\" and commit the result\n", *out)
			code = 1
		}
	} else {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			return fail(err)
		}
	}

	for _, c := range s.Violations {
		fmt.Fprintf(stderr, "licenses: %s %s: license %s is not allowed by the policy\n", c.Name, c.Version, c.License)
		code = 1
	}
	fmt.Fprintf(stdout, "%d Go modules, %d npm packages, %d with a license the policy does not allow\n",
		len(goMods), len(npmPkgs), len(s.Violations))
	return code
}

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type platform struct{ goos, goarch string }

// goListFunc runs "go list -deps -json=Module ." in dir for a platform and
// returns its output.
type goListFunc func(dir string, p platform) ([]byte, error)

func runGoList(dir string, p platform) ([]byte, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=Module", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+p.goos, "GOARCH="+p.goarch, "GOFLAGS=-mod=readonly")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list for %s/%s: %v: %s", p.goos, p.goarch, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

type goModule struct {
	Path    string
	Version string
	Main    bool
	Dir     string
	Replace *goModule
}

// goModules returns the Go modules, other than the main module, that contain
// a package linked into the binary built from dir on any of the platforms,
// sorted by path.
func goModules(dir string, platforms []platform, list goListFunc) ([]component, error) {
	byPath := map[string]component{}
	for _, p := range platforms {
		out, err := list(dir, p)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var pkg struct{ Module *goModule }
			if err := dec.Decode(&pkg); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, fmt.Errorf("go list output: %w", err)
			}
			m := pkg.Module
			if m == nil || m.Main { // standard library, or funnel itself
				continue
			}
			if _, ok := byPath[m.Path]; ok {
				continue
			}
			c := component{Name: m.Path, Version: m.Version}
			src := m.Dir
			if r := m.Replace; r != nil {
				c.Version = strings.TrimSpace(r.Path + " " + r.Version)
				src = r.Dir
			}
			if src == "" {
				return nil, fmt.Errorf("go list did not report the directory of module %s (run go mod download)", m.Path)
			}
			lic, err := licenseOfDir(src)
			if err != nil {
				return nil, fmt.Errorf("module %s: %w", m.Path, err)
			}
			c.License = lic
			byPath[m.Path] = c
		}
	}
	return sortedComponents(byPath), nil
}

// buildOnly are dependencies in webdash/package.json that build the web
// dashboard and are not bundled into it.
var buildOnly = map[string]bool{
	"react-app-rewired": true,
	"react-scripts":     true,
}

type lockPackage struct {
	Version              string            `json:"version"`
	License              json.RawMessage   `json:"license"`
	Dependencies         map[string]string `json:"dependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`
}

// npmPackages returns the npm packages bundled into the web dashboard,
// according to the package-lock.json (lockfileVersion 2 or 3) at lockPath,
// with the licenses of the packages installed in installDir, sorted by name
// and version.
func npmPackages(lockPath, installDir string) ([]component, error) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil, err
	}
	var lock struct {
		LockfileVersion int                    `json:"lockfileVersion"`
		Packages        map[string]lockPackage `json:"packages"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("%s: %w", lockPath, err)
	}
	root, ok := lock.Packages[""]
	if lock.LockfileVersion < 2 || !ok {
		return nil, fmt.Errorf("%s: lockfileVersion 2 or later with a root package is required", lockPath)
	}
	if _, err := os.Stat(filepath.Join(installDir, "node_modules")); err != nil {
		return nil, fmt.Errorf("the web dashboard packages are not installed in %s: run \"make licenses\"", installDir)
	}

	// Walk the dependency graph from the runtime dependencies of the root.
	var queue []string
	for name := range root.Dependencies {
		if !buildOnly[name] {
			queue = append(queue, resolveNpm(lock.Packages, "", name))
		}
	}
	seen := map[string]bool{}
	byKey := map[string]component{}
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		pkg := lock.Packages[key]
		for name := range pkg.Dependencies {
			queue = append(queue, resolveNpm(lock.Packages, key, name))
		}
		// Optional dependencies are only bundled if they are installed:
		// resolveNpm returns "" for those that are not in the lockfile.
		for name := range pkg.OptionalDependencies {
			queue = append(queue, resolveNpm(lock.Packages, key, name))
		}
		for name := range pkg.PeerDependencies {
			if !pkg.PeerDependenciesMeta[name].Optional {
				queue = append(queue, resolveNpm(lock.Packages, key, name))
			}
		}

		lic, err := npmLicense(filepath.Join(installDir, filepath.FromSlash(key)), pkg.License)
		if err != nil {
			return nil, err
		}
		name := key[strings.LastIndex(key, "node_modules/")+len("node_modules/"):]
		byKey[key] = component{Name: name, Version: pkg.Version, License: lic}
	}
	return sortedComponents(byKey), nil
}

// resolveNpm returns the key of the package that a package installed at from
// ("" for the root) gets when it requires name, as Node.js resolves it: the
// nearest node_modules directory, from the package's own up to the root.
// It returns "" if the package is not in the lockfile.
func resolveNpm(packages map[string]lockPackage, from, name string) string {
	dir := from
	for {
		key := path.Join(dir, "node_modules", name)
		if _, ok := packages[key]; ok {
			return key
		}
		if dir == "" {
			return ""
		}
		i := strings.LastIndex(dir, "/node_modules/")
		if i < 0 {
			dir = ""
		} else {
			dir = dir[:i]
		}
	}
}

// npmLicense returns the license of the npm package installed in dir: the
// "license" (or legacy "licenses") field of its package.json, else the one
// recorded in the lockfile, else the license found in its license files.
func npmLicense(dir string, fromLock json.RawMessage) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", fmt.Errorf("installed npm package: %w (run \"make licenses\")", err)
	}
	var manifest struct {
		License  json.RawMessage   `json:"license"`
		Licenses []json.RawMessage `json:"licenses"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Join(dir, "package.json"), err)
	}
	if l := licenseField(manifest.License); l != "" {
		return l, nil
	}
	var alternatives []string
	for _, raw := range manifest.Licenses {
		if l := licenseField(raw); l != "" {
			alternatives = append(alternatives, l)
		}
	}
	if len(alternatives) > 0 {
		return strings.Join(alternatives, " OR "), nil
	}
	if l := licenseField(fromLock); l != "" {
		return l, nil
	}
	return licenseOfDir(dir)
}

// licenseField returns the license in a package.json "license" field, which
// is an SPDX expression or, in old packages, an object {"type": ...}.
func licenseField(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return strings.TrimSpace(obj.Type)
	}
	return ""
}

// sortedComponents returns the components sorted by name, then version.
func sortedComponents(m map[string]component) []component {
	list := make([]component, 0, len(m))
	for _, c := range m {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		return list[i].Version < list[j].Version
	})
	return list
}

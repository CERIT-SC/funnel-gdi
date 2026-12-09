package main

import (
	_ "embed"
	"io"
	"sort"
	"strings"
	"text/template"
)

//go:embed summary.md.tmpl
var summaryTemplate string

// licenseRow is one license expression found among the components.
type licenseRow struct {
	License  string
	Category category
	Go, NPM  int
}

// summary is the data of the license compliance summary page.
type summary struct {
	Go, NPM     []component
	Licenses    []licenseRow
	Conditional []component // weak copyleft: allowed with conditions
	Violations  []component // not allowed by the policy
	Permissive  []string    // licenses allowed by the policy, per category
	WeakCopy    []string
}

func newSummary(goMods, npmPkgs []component) *summary {
	s := &summary{
		Go:         goMods,
		NPM:        npmPkgs,
		Permissive: allowedLicenses(permissive),
		WeakCopy:   allowedLicenses(weakCopyleft),
	}
	rows := map[string]*licenseRow{}
	add := func(c component, isGo bool) {
		r := rows[c.License]
		if r == nil {
			r = &licenseRow{License: c.License, Category: evaluate(c.License)}
			rows[c.License] = r
		}
		if isGo {
			r.Go++
		} else {
			r.NPM++
		}
		switch r.Category {
		case weakCopyleft:
			s.Conditional = append(s.Conditional, c)
		case notAllowed:
			s.Violations = append(s.Violations, c)
		}
	}
	for _, c := range goMods {
		add(c, true)
	}
	for _, c := range npmPkgs {
		add(c, false)
	}
	for _, r := range rows {
		s.Licenses = append(s.Licenses, *r)
	}
	// Most used first; ties by name, so the output is stable.
	sort.Slice(s.Licenses, func(i, j int) bool {
		a, b := s.Licenses[i], s.Licenses[j]
		if a.Go+a.NPM != b.Go+b.NPM {
			return a.Go+a.NPM > b.Go+b.NPM
		}
		return a.License < b.License
	})
	return s
}

func (s *summary) render(w io.Writer) error {
	t, err := template.New("summary").Funcs(template.FuncMap{
		"join": strings.Join,
		"buildOnly": func() []string {
			return strings.Split(joinAnd(buildOnly), " AND ")
		},
		// cell escapes the characters that end a Markdown table cell.
		"cell": func(v string) string { return strings.ReplaceAll(v, "|", `\|`) },
	}).Parse(summaryTemplate)
	if err != nil {
		return err
	}
	return t.Execute(w, s)
}

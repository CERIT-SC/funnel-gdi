package main

import (
	"strings"
)

// category is how the license policy treats a license.
type category int

const (
	// notAllowed: the component must not be distributed with funnel-gdi
	// before the maintainer has reviewed it (strong copyleft, unknown).
	notAllowed category = iota
	// weakCopyleft: allowed while the component is used unmodified; its
	// source is published, and changes to its files must be published under
	// the same license.
	weakCopyleft
	// permissive: allowed; the copyright and license notices are kept.
	permissive
)

func (c category) String() string {
	switch c {
	case permissive:
		return "Permissive"
	case weakCopyleft:
		return "Weak copyleft (file-level)"
	}
	return "Not allowed"
}

// policy lists the licenses allowed in funnel-gdi, which is distributed under
// the MIT license, by their SPDX identifiers. Any other license is not
// allowed.
var policy = map[string]category{
	"0BSD":          permissive,
	"Apache-2.0":    permissive,
	"BlueOak-1.0.0": permissive,
	"BSD-2-Clause":  permissive,
	"BSD-3-Clause":  permissive,
	"CC0-1.0":       permissive,
	"ISC":           permissive,
	"MIT":           permissive,
	"MIT-0":         permissive,
	"Python-2.0":    permissive,
	"Unlicense":     permissive,
	"Zlib":          permissive,
	"MPL-2.0":       weakCopyleft,
}

// allowedLicenses returns the licenses of a category in the policy, sorted.
func allowedLicenses(c category) []string {
	set := map[string]bool{}
	for l, lc := range policy {
		if lc == c {
			set[l] = true
		}
	}
	return strings.Split(joinAnd(set), " AND ")
}

// evaluate returns the category of an SPDX license expression: with OR the
// best of the alternatives (the licensee may choose), with AND the worst of
// the parts (all apply). An invalid expression is not allowed.
func evaluate(expr string) category {
	p := &exprParser{tokens: tokenize(expr)}
	c, ok := p.or()
	if !ok || p.pos != len(p.tokens) {
		return notAllowed
	}
	return c
}

func tokenize(expr string) []string {
	expr = strings.NewReplacer("(", " ( ", ")", " ) ").Replace(expr)
	return strings.Fields(expr)
}

// exprParser parses SPDX license expressions:
//
//	or   = and { "OR" and }
//	and  = atom { "AND" atom }
//	atom = "(" or ")" | license [ "WITH" exception ]
type exprParser struct {
	tokens []string
	pos    int
}

func (p *exprParser) next() string {
	if p.pos < len(p.tokens) {
		return p.tokens[p.pos]
	}
	return ""
}

func (p *exprParser) or() (category, bool) {
	c, ok := p.and()
	for ok && strings.EqualFold(p.next(), "OR") {
		p.pos++
		var d category
		d, ok = p.and()
		c = max(c, d)
	}
	return c, ok
}

func (p *exprParser) and() (category, bool) {
	c, ok := p.atom()
	for ok && strings.EqualFold(p.next(), "AND") {
		p.pos++
		var d category
		d, ok = p.atom()
		c = min(c, d)
	}
	return c, ok
}

func (p *exprParser) atom() (category, bool) {
	tok := p.next()
	switch {
	case tok == "(":
		p.pos++
		c, ok := p.or()
		if !ok || p.next() != ")" {
			return notAllowed, false
		}
		p.pos++
		return c, true
	case tok == "", tok == ")", strings.EqualFold(tok, "AND"), strings.EqualFold(tok, "OR"), strings.EqualFold(tok, "WITH"):
		return notAllowed, false
	}
	p.pos++
	c := policy[tok] // a license missing from the policy is notAllowed
	if strings.EqualFold(p.next(), "WITH") {
		// A license exception, e.g. "Apache-2.0 WITH LLVM-exception", only
		// grants additional permissions.
		p.pos++
		if exc := p.next(); exc == "" || exc == "(" || exc == ")" {
			return notAllowed, false
		}
		p.pos++
	}
	return c, true
}

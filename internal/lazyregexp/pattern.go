// Package lazyregexp keeps static format recognizers off the application's
// startup path. A pattern is immutable and safe for concurrent use.
package lazyregexp

import (
	"regexp"
	"sync"
)

type Pattern struct {
	expr string
	once sync.Once
	re   *regexp.Regexp
}

// New is for constant patterns only. Compile user-supplied expressions with
// regexp.Compile so errors can be returned at the point of entry.
func New(expr string) *Pattern    { return &Pattern{expr: expr} }
func (p *Pattern) String() string { return p.expr }

func (p *Pattern) compiled() *regexp.Regexp {
	p.once.Do(func() { p.re = regexp.MustCompile(p.expr) })
	return p.re
}
func (p *Pattern) FindStringIndex(s string) []int       { return p.compiled().FindStringIndex(s) }
func (p *Pattern) MatchString(s string) bool            { return p.compiled().MatchString(s) }
func (p *Pattern) FindStringSubmatch(s string) []string { return p.compiled().FindStringSubmatch(s) }
func (p *Pattern) FindStringSubmatchIndex(s string) []int {
	return p.compiled().FindStringSubmatchIndex(s)
}
func (p *Pattern) FindAllString(s string, n int) []string { return p.compiled().FindAllString(s, n) }
func (p *Pattern) FindAllStringIndex(s string, n int) [][]int {
	return p.compiled().FindAllStringIndex(s, n)
}
func (p *Pattern) FindAllStringSubmatch(s string, n int) [][]string {
	return p.compiled().FindAllStringSubmatch(s, n)
}
func (p *Pattern) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return p.compiled().FindAllStringSubmatchIndex(s, n)
}
func (p *Pattern) Split(s string, n int) []string { return p.compiled().Split(s, n) }
func (p *Pattern) ReplaceAllString(s, repl string) string {
	return p.compiled().ReplaceAllString(s, repl)
}
func (p *Pattern) ReplaceAllStringFunc(s string, fn func(string) string) string {
	return p.compiled().ReplaceAllStringFunc(s, fn)
}

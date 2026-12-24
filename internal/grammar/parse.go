// Package grammar turns sentence templates into a matcher that finds intents and slots.
//
// A template looks like this:
//
//	[SetLight]
//	place = (kitchen | living room:lounge){room}
//	(turn | switch) (on | off){state} [the] <place> light
//	set [the] <place> light to (0..100){level} [percent]
package grammar

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Error is a mistake in the text, with its line.
type Error struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

func (e Error) Error() string {
	if e.Line == 0 {
		return e.Text
	}
	return fmt.Sprintf("Line %d: %s", e.Line, e.Text)
}

type kind int

const (
	seq kind = iota
	alt
	word
	number
)

type node struct {
	kind   kind
	kids   []*node
	text   string // word
	lo, hi int
	out    *string // replaces the matched words
	tag    string
}

// Intent is one section with its sentences.
type Intent struct {
	Name  string
	Tags  []string
	Lines []Line
	root  *node
}

// Line is one sentence template.
type Line struct {
	N    int
	Text string
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,59}$`)
	ruleRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_]*)\s*=\s*(.+)$`)
	slotRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,59}$`)
)

// SlotName reports whether s can be used as $s.
func SlotName(s string) bool { return slotRe.MatchString(s) }

// Grammar is a compiled set of intents.
type Grammar struct {
	Intents []Intent
	g       graph
}

const maxStates = 40000

// Compile reads a template text. Slots are lists of values, each a small template of its own.
func Compile(text string, slots map[string][]string) (*Grammar, []Error) {
	type rule struct {
		n    int
		text string
	}
	type section struct {
		Intent
		rules map[string]rule
	}
	var errs []Error
	var secs []*section
	fail := func(n int, f string, a ...any) { errs = append(errs, Error{n, fmt.Sprintf(f, a...)}) }
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		n := i + 1
		if l = strings.TrimSpace(l); l == "" || l[0] == '#' {
			continue
		}
		if l[0] == '[' && strings.IndexByte(l, ']') == len(l)-1 && nameRe.MatchString(l[1:len(l)-1]) {
			name := l[1 : len(l)-1]
			if slices.ContainsFunc(secs, func(s *section) bool { return strings.EqualFold(s.Name, name) }) {
				fail(n, "The intent %s exists twice.", name)
			}
			secs = append(secs, &section{Intent{Name: name}, map[string]rule{}})
			continue
		}
		if len(secs) == 0 {
			fail(n, "Start with an intent name in square brackets, such as [SetLight].")
			return nil, errs
		}
		s := secs[len(secs)-1]
		if m := ruleRe.FindStringSubmatch(l); m != nil {
			if _, ok := s.rules[m[1]]; ok {
				fail(n, "The rule %s exists twice in %s.", m[1], s.Name)
			}
			s.rules[m[1]] = rule{n, m[2]}
			continue
		}
		s.Lines = append(s.Lines, Line{n, strings.TrimPrefix(l, `\`)})
	}
	if len(secs) == 0 && len(errs) == 0 {
		fail(0, "Add an intent with at least one sentence.")
	}
	lists := map[string]*node{}
	list := func(name string) (*node, error) {
		if x, ok := lists[name]; ok {
			return x, nil
		}
		vals, ok := slots[name]
		if !ok {
			return nil, fmt.Errorf("there is no word list called $%s", name)
		}
		x := &node{kind: alt}
		for _, v := range vals {
			said, value, has := cutLast(v)
			p := parser{s: said, slot: true}
			k, err := p.all()
			if err != nil {
				return nil, fmt.Errorf("in the word list $%s, “%s”: %w", name, v, err)
			}
			if has {
				k = &node{kind: seq, kids: []*node{k}, out: &value}
			}
			x.kids = append(x.kids, k)
		}
		if len(x.kids) == 0 {
			return nil, fmt.Errorf("the word list $%s is empty", name)
		}
		lists[name] = x
		return x, nil
	}
	g := &Grammar{}
	for _, s := range secs {
		var open []string
		var ref func(name string) (*node, error)
		ref = func(name string) (*node, error) {
			sec := s
			if in, r, ok := strings.Cut(name, "."); ok {
				i := slices.IndexFunc(secs, func(x *section) bool { return x.Name == in })
				if i < 0 {
					return nil, fmt.Errorf("there is no intent called %s", in)
				}
				sec, name = secs[i], r
			}
			r, ok := sec.rules[name]
			if !ok {
				return nil, fmt.Errorf("there is no rule called <%s>", name)
			}
			id := sec.Name + "." + name
			if slices.Contains(open, id) || len(open) > 20 {
				return nil, fmt.Errorf("the rule <%s> refers to itself", name)
			}
			open = append(open, id)
			old := s
			s = sec
			defer func() { open, s = open[:len(open)-1], old }()
			p := parser{s: r.text, list: list, ref: ref}
			return p.all()
		}
		s.root = &node{kind: alt}
		for _, l := range s.Lines {
			p := parser{s: l.Text, list: list, ref: ref}
			x, err := p.all()
			if err != nil {
				fail(l.N, "%s.", sentence(err.Error()))
				continue
			}
			if x.empty() {
				fail(l.N, "This sentence can be empty. At least one word has to be required.")
				continue
			}
			s.root.kids = append(s.root.kids, x)
		}
		if len(s.Lines) == 0 {
			fail(0, "The intent %s has no sentences.", s.Name)
		}
		s.root.tags(&s.Tags)
		g.Intents = append(g.Intents, s.Intent)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	for i := range g.Intents {
		end := g.g.add(g.Intents[i].root, 0)
		if end < 0 {
			return nil, []Error{{0, "The grammar is too large. Use shorter word lists or fewer nested groups."}}
		}
		g.g.final = append(g.g.final, end)
	}
	return g, nil
}

func sentence(s string) string {
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// cutLast splits “living room:lounge” of a word list into what is said and its value.
func cutLast(v string) (string, string, bool) {
	i := strings.LastIndexByte(v, ':')
	if i < 0 || strings.ContainsAny(v[i:], ")]|") {
		return v, "", false
	}
	return v[:i], strings.TrimSpace(v[i+1:]), true
}

func (x *node) empty() bool {
	switch x.kind {
	case word, number:
		return false
	case alt:
		return slices.ContainsFunc(x.kids, (*node).empty)
	}
	return !slices.ContainsFunc(x.kids, func(k *node) bool { return !k.empty() })
}

func (x *node) tags(out *[]string) {
	if x.tag != "" && !slices.Contains(*out, x.tag) {
		*out = append(*out, x.tag)
	}
	for _, k := range x.kids {
		k.tags(out)
	}
}

// Count returns the number of different sentences, up to a limit.
func (in Intent) Count() int64 { return in.root.count() }

const lots = int64(1e12)

func (x *node) count() int64 {
	switch x.kind {
	case word:
		return 1
	case number:
		return int64(x.hi - x.lo + 1)
	case alt:
		n := int64(0)
		for _, k := range x.kids {
			n = min(lots, n+k.count())
		}
		return n
	}
	n := int64(1)
	for _, k := range x.kids {
		c := k.count()
		if n > lots/max(1, c) {
			return lots
		}
		n *= c
	}
	return n
}

// Sample writes one sentence; pick chooses between n alternatives.
func (in Intent) Sample(pick func(n int) int) string {
	var out []string
	in.root.sample(pick, &out)
	return strings.Join(out, " ")
}

func (x *node) sample(pick func(int) int, out *[]string) {
	switch x.kind {
	case word:
		*out = append(*out, x.text)
	case number:
		*out = append(*out, strconv.Itoa(x.lo+pick(x.hi-x.lo+1)))
	case alt:
		x.kids[pick(len(x.kids))].sample(pick, out)
	default:
		for _, k := range x.kids {
			k.sample(pick, out)
		}
	}
}

type parser struct {
	s     string
	i     int
	depth int
	slot  bool
	list  func(string) (*node, error)
	ref   func(string) (*node, error)
}

func (p *parser) all() (*node, error) {
	if len(p.s) > 4000 {
		return nil, fmt.Errorf("the line is too long")
	}
	x, err := p.alts()
	if err == nil && p.i < len(p.s) {
		err = fmt.Errorf("unexpected “%c” at position %d", p.s[p.i], p.i+1)
	}
	return x, err
}

func (p *parser) space() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *parser) alts() (*node, error) {
	out := &node{kind: alt}
	for {
		x, err := p.seq()
		if err != nil {
			return nil, err
		}
		if len(x.kids) == 0 {
			return nil, fmt.Errorf("a group or an alternative is empty")
		}
		out.kids = append(out.kids, x)
		if p.i >= len(p.s) || p.s[p.i] != '|' {
			break
		}
		p.i++
	}
	if len(out.kids) == 1 {
		return out.kids[0], nil
	}
	return out, nil
}

func (p *parser) seq() (*node, error) {
	out := &node{kind: seq}
	for {
		p.space()
		if p.i >= len(p.s) || strings.IndexByte("|)]", p.s[p.i]) >= 0 {
			return out, nil
		}
		x, err := p.atom()
		if err != nil {
			return nil, err
		}
		if err := p.suffix(x); err != nil {
			return nil, err
		}
		out.kids = append(out.kids, x)
	}
}

func (p *parser) until(c byte, what string) (string, error) {
	j := strings.IndexByte(p.s[p.i:], c)
	if j < 0 {
		return "", fmt.Errorf("“%c” is missing after %s", c, what)
	}
	v := p.s[p.i : p.i+j]
	p.i += j + 1
	return strings.TrimSpace(v), nil
}

const special = " \t()[]{}<>|$:"

func (p *parser) plain() string {
	a := p.i
	for p.i < len(p.s) && strings.IndexByte(special, p.s[p.i]) < 0 {
		p.i++
	}
	return p.s[a:p.i]
}

func (p *parser) atom() (*node, error) {
	if p.depth++; p.depth > 60 {
		return nil, fmt.Errorf("the groups are nested too deeply")
	}
	defer func() { p.depth-- }()
	switch c := p.s[p.i]; c {
	case '(', '[':
		p.i++
		x, err := p.alts()
		if err != nil {
			return nil, err
		}
		end := byte(')')
		if c == '[' {
			end = ']'
		}
		if p.i >= len(p.s) || p.s[p.i] != end {
			return nil, fmt.Errorf("“%c” is missing", end)
		}
		p.i++
		x = &node{kind: seq, kids: []*node{x}}
		if c == '[' {
			x = &node{kind: alt, kids: []*node{x, {kind: seq}}}
		}
		return x, nil
	case '<':
		p.i++
		name, err := p.until('>', "a rule name")
		if err != nil {
			return nil, err
		}
		if p.ref == nil {
			return nil, fmt.Errorf("rules cannot be used here")
		}
		x, err := p.ref(name)
		if err != nil {
			return nil, err
		}
		return &node{kind: seq, kids: []*node{x}}, nil
	case '$':
		p.i++
		name := p.plain()
		if p.slot || p.list == nil {
			return nil, fmt.Errorf("a word list cannot use another list")
		}
		x, err := p.list(name)
		if err != nil {
			return nil, err
		}
		return &node{kind: seq, kids: []*node{x}}, nil
	case '{', '}', ')', ']', '>', ':':
		return nil, fmt.Errorf("unexpected “%c” at position %d", c, p.i+1)
	}
	w := p.plain()
	if a, b, ok := strings.Cut(w, ".."); ok {
		lo, e1 := strconv.Atoi(a)
		hi, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || lo < 0 || hi < lo || hi > 1000000 {
			return nil, fmt.Errorf("“%s” is not a range such as 0..100", w)
		}
		return &node{kind: number, lo: lo, hi: hi}, nil
	}
	ts := Words(w)
	if len(ts) == 0 {
		return nil, fmt.Errorf("“%s” contains no letters", w)
	}
	// light[s] is light or lights
	if len(ts) == 1 && p.i < len(p.s) && p.s[p.i] == '[' {
		if j := strings.IndexByte(p.s[p.i:], ']'); j > 1 && len(Words(p.s[p.i+1:p.i+j])) == 1 && !strings.ContainsAny(p.s[p.i+1:p.i+j], special) {
			long := Words(w + p.s[p.i+1:p.i+j])
			p.i += j + 1
			if len(long) == 1 {
				return &node{kind: alt, kids: []*node{{kind: word, text: ts[0]}, {kind: word, text: long[0]}}}, nil
			}
		}
	}
	// number words that follow each other form one number
	for {
		save := p.i
		p.space()
		n := p.plain()
		if n == "" || p.i < len(p.s) && (p.s[p.i] == ':' || p.s[p.i] == '{') || strings.Contains(n, "..") {
			p.i = save
			break
		}
		next := Words(n)
		if joined := Words(w + " " + n); len(next) == 0 || len(joined) >= len(ts)+len(next) {
			p.i = save
			break
		}
		w += " " + n
		ts = Words(w)
	}
	if len(ts) == 1 {
		return &node{kind: word, text: ts[0]}, nil
	}
	x := &node{kind: seq}
	for _, t := range ts {
		x.kids = append(x.kids, &node{kind: word, text: t})
	}
	return x, nil
}

// suffix reads “:replacement” and “{tag}” or “{tag:value}”.
func (p *parser) suffix(x *node) error {
	if p.i < len(p.s) && p.s[p.i] == ':' {
		p.i++
		v := ""
		if p.i < len(p.s) && p.s[p.i] == '(' {
			p.i++
			var err error
			if v, err = p.until(')', "a replacement"); err != nil {
				return err
			}
		} else {
			v = p.plain()
		}
		x.out = &v
	}
	if p.i < len(p.s) && p.s[p.i] == '{' {
		if p.slot {
			return fmt.Errorf("tags belong in the sentences, not in word lists")
		}
		p.i++
		t, err := p.until('}', "a tag")
		if err != nil {
			return err
		}
		t, v, has := strings.Cut(t, ":")
		if !slotRe.MatchString(t) {
			return fmt.Errorf("a tag such as {room} uses small letters, digits and _")
		}
		if has {
			x.out = &v
		}
		x.tag = t
	}
	return nil
}

package grammar

import (
	"container/heap"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var units = map[string]int{"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19}
var tens = map[string]int{"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90}

// Words splits a sentence into small-letter words. English number words become digits.
func Words(s string) []string {
	raw := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(s, "’", "'")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '\''
	})
	out := []string{}
	for i := 0; i < len(raw); {
		n, used := numeral(raw[i:])
		if used > 0 {
			out = append(out, strconv.Itoa(n))
			i += used
			continue
		}
		if w := strings.Trim(raw[i], "'"); w != "" {
			out = append(out, w)
		}
		i++
	}
	return out
}

func small(w []string) (int, int) {
	if len(w) == 0 {
		return 0, 0
	}
	if v, ok := units[w[0]]; ok {
		return v, 1
	}
	v, ok := tens[w[0]]
	if !ok {
		return 0, 0
	}
	if len(w) > 1 {
		if u, ok := units[w[1]]; ok && u > 0 && u < 10 {
			return v + u, 2
		}
	}
	return v, 1
}

func numeral(w []string) (int, int) {
	n, used := small(w)
	if used == 0 || used >= len(w) || w[used] != "hundred" || n == 0 || n > 9 {
		return n, used
	}
	n, used = n*100, used+1
	rest := w[used:]
	and := 0
	if len(rest) > 1 && rest[0] == "and" {
		and = 1
	}
	if m, u := small(rest[and:]); u > 0 {
		return n + m, used + and + u
	}
	return n, used
}

type edgeKind uint8

const (
	eps edgeKind = iota
	take
	digits
	open
	shut
)

type edge struct {
	kind   edgeKind
	to     int
	word   string
	lo, hi int
	node   *node
}

type graph struct {
	edges [][]edge
	final []int
}

func (g *graph) state() int { g.edges = append(g.edges, nil); return len(g.edges) - 1 }

func (g *graph) link(from int, e edge) int {
	g.edges[from] = append(g.edges[from], e)
	return e.to
}

// add appends the part and returns its end state, or -1 when the graph is too large.
func (g *graph) add(x *node, from int) int {
	if len(g.edges) == 0 {
		g.state()
	}
	if len(g.edges) > maxStates {
		return -1
	}
	mark := x.tag != "" || x.out != nil
	if mark {
		from = g.link(from, edge{kind: open, to: g.state(), node: x})
	}
	end := from
	switch x.kind {
	case word:
		end = g.link(from, edge{kind: take, to: g.state(), word: x.text})
	case number:
		end = g.link(from, edge{kind: digits, to: g.state(), lo: x.lo, hi: x.hi})
	case seq:
		for _, k := range x.kids {
			if end = g.add(k, end); end < 0 {
				return -1
			}
		}
	case alt:
		end = g.state()
		for _, k := range x.kids {
			e := g.add(k, g.link(from, edge{to: g.state()}))
			if e < 0 {
				return -1
			}
			g.link(e, edge{to: end})
		}
	}
	if mark {
		end = g.link(end, edge{kind: shut, to: g.state(), node: x})
	}
	return end
}

// Slot is a value found in a sentence.
type Slot struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Raw   string `json:"raw"`
}

// Token is a word of the sentence and how it was used.
type Token struct {
	Word string `json:"word"`
	Slot string `json:"slot,omitempty"`
	Note string `json:"note,omitempty"` // "extra" or the word it was read as
}

// Result is the best reading of a sentence.
type Result struct {
	Intent     string   `json:"intent"`
	Confidence float64  `json:"confidence"`
	Text       string   `json:"text"`
	Slots      []Slot   `json:"slots"`
	Tokens     []Token  `json:"tokens"`
	Missing    []string `json:"missing,omitempty"`
	Also       []string `json:"also,omitempty"` // other intents that fit equally well
}

// Values returns the slots as a map; the last value of a name wins.
func (r Result) Values() map[string]string {
	out := map[string]string{}
	for _, s := range r.Slots {
		out[s.Name] = s.Value
	}
	return out
}

// Costs of departing from the grammar, in hundredths of a word.
const (
	extraCost = 90
	missCost  = 100
	typoCost  = 35
)

type item struct {
	cost, pos, state int
}
type queue []item

func (q queue) Len() int { return len(q) }
func (q queue) Less(a, b int) bool {
	if q[a].cost != q[b].cost {
		return q[a].cost < q[b].cost
	}
	return q[a].pos > q[b].pos
}
func (q queue) Swap(a, b int) { q[a], q[b] = q[b], q[a] }
func (q *queue) Push(x any)   { *q = append(*q, x.(item)) }
func (q *queue) Pop() any     { o := *q; x := o[len(o)-1]; *q = o[:len(o)-1]; return x }

type step struct {
	from int32 // key of the previous position, -1 at the start
	edge int32 // index in the edges of that state, -1 for an extra word
	miss bool  // the word of the edge was not said
}

// Match returns the closest intent, or nil when no sentence is near enough.
// The confidence is 1 minus the cost of the differences per word.
func (g *Grammar) Match(text string, threshold float64) *Result {
	ws := Words(text)
	if len(ws) == 0 || len(ws) > 60 {
		return nil
	}
	limit := int((1 - threshold) * float64(len(ws)) * 100)
	states := len(g.g.edges)
	key := func(pos, st int) int { return pos*states + st }
	best := map[int]int{0: 0}
	prev := map[int]step{0: {-1, -1, false}}
	done := map[int]bool{}
	q := &queue{{0, 0, 0}}
	push := func(from, pos, st, cost, e int, miss bool) {
		if cost > limit {
			return
		}
		k := key(pos, st)
		if c, ok := best[k]; !ok || cost < c {
			best[k], prev[k] = cost, step{int32(from), int32(e), miss}
			heap.Push(q, item{cost, pos, st})
		}
	}
	for q.Len() > 0 {
		it := heap.Pop(q).(item)
		k := key(it.pos, it.state)
		if done[k] {
			continue
		}
		done[k] = true
		if it.pos < len(ws) {
			push(k, it.pos+1, it.state, it.cost+extraCost, -1, false)
		}
		for i, e := range g.g.edges[it.state] {
			switch e.kind {
			case take:
				if it.pos < len(ws) {
					if w := ws[it.pos]; w == e.word {
						push(k, it.pos+1, e.to, it.cost, i, false)
					} else if near(w, e.word) {
						push(k, it.pos+1, e.to, it.cost+typoCost, i, false)
					}
				}
				push(k, it.pos, e.to, it.cost+missCost, i, true)
			case digits:
				if it.pos < len(ws) {
					if n, err := strconv.Atoi(ws[it.pos]); err == nil && n >= e.lo && n <= e.hi {
						push(k, it.pos+1, e.to, it.cost, i, false)
					}
				}
			default:
				push(k, it.pos, e.to, it.cost, i, false)
			}
		}
	}
	win, cost := -1, 0
	for i, f := range g.g.final {
		if c, ok := best[key(len(ws), f)]; ok && (win < 0 || c < cost) {
			win, cost = i, c
		}
	}
	if win < 0 {
		return nil
	}
	r := &Result{Intent: g.Intents[win].Name, Confidence: float64(100-cost/len(ws)) / 100, Slots: []Slot{}}
	for i, f := range g.g.final {
		if c, ok := best[key(len(ws), f)]; ok && i != win && c == cost {
			r.Also = append(r.Also, g.Intents[i].Name)
		}
	}
	g.trace(r, ws, prev, states, key(len(ws), g.g.final[win]))
	return r
}

func (g *Grammar) trace(r *Result, ws []string, prev map[int]step, states, k int) {
	type move struct {
		pos int
		e   *edge
		st  step
	}
	path := []move{}
	for prev[k].from >= 0 {
		s := prev[k]
		m := move{pos: k / states, st: s}
		if s.edge >= 0 {
			m.e = &g.g.edges[int(s.from)%states][s.edge]
		}
		path = append(path, m)
		k = int(s.from)
	}
	slices.Reverse(path)
	type frame struct {
		n        *node
		out, raw []string
		first    int
	}
	stack := []frame{{}}
	put := func(out, raw string) {
		for i := range stack {
			if raw != "" {
				stack[i].raw = append(stack[i].raw, raw)
			}
		}
		if out != "" {
			t := &stack[len(stack)-1]
			t.out = append(t.out, out)
		}
	}
	for _, m := range path {
		switch {
		case m.e == nil:
			r.Tokens = append(r.Tokens, Token{Word: ws[m.pos-1], Note: "extra"})
		case m.st.miss:
			r.Missing = append(r.Missing, m.e.word)
			put(m.e.word, "")
		case m.e.kind == take || m.e.kind == digits:
			t := Token{Word: ws[m.pos-1]}
			w := t.Word
			if m.e.kind == take && w != m.e.word {
				t.Note, w = m.e.word, m.e.word
			}
			r.Tokens = append(r.Tokens, t)
			put(w, t.Word)
		case m.e.kind == open:
			stack = append(stack, frame{n: m.e.node, first: len(r.Tokens)})
		case m.e.kind == shut:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			v := strings.Join(f.out, " ")
			if f.n.out != nil {
				v = *f.n.out
			}
			if f.n.tag != "" {
				r.Slots = append(r.Slots, Slot{f.n.tag, v, strings.Join(f.raw, " ")})
				for i := f.first; i < len(r.Tokens); i++ {
					if r.Tokens[i].Note != "extra" {
						r.Tokens[i].Slot = f.n.tag
					}
				}
			}
			put(v, "")
		}
	}
	r.Text = strings.Join(stack[0].out, " ")
}

// near accepts one wrong, missing or swapped letter in words of four letters or more.
func near(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 4 || len(y)-len(x) > 1 || unicode.IsDigit(x[0]) || unicode.IsDigit(y[0]) {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) < len(y) {
		return slices.Equal(x[i:], y[i+1:])
	}
	if i == len(x) || slices.Equal(x[i+1:], y[i+1:]) {
		return true
	}
	return i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:])
}

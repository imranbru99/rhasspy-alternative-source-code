package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/rhasspy-alternative-source-code/internal/grammar"
	"github.com/imranbru99/rhasspy-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS versions(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, grammar_id INTEGER NOT NULL, n INTEGER NOT NULL, text TEXT NOT NULL, lists TEXT NOT NULL, author TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(grammar_id,n));
CREATE TABLE IF NOT EXISTS commands(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, grammar_id INTEGER NOT NULL, said TEXT NOT NULL, intent TEXT NOT NULL DEFAULT '', confidence INTEGER NOT NULL DEFAULT 0, slots TEXT NOT NULL DEFAULT '[]', site TEXT NOT NULL DEFAULT '', reply TEXT NOT NULL DEFAULT '', handled TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, millis INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_commands ON commands(workspace_id,id);
`

type service struct {
	a  *platform.App
	mu sync.Mutex
	m  map[int64]live // published grammars by record
}

type live struct {
	version int64
	g       *grammar.Grammar
}

// Setup registers modules and pages.
func Setup(_ context.Context, a *platform.App) error {
	s := &service{a: a, m: map[int64]live{}}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	if a.DB.Int("SELECT COUNT(*) FROM pragma_table_info('grammars') WHERE name='live'") == 0 {
		if _, err := a.DB.Exec("ALTER TABLE grammars ADD COLUMN live INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	s.routes()
	a.Dashboard = s.console
	a.Starter = func(ws, owner int64) error { return s.starter(ws, owner) }
	return nil
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "grammars", Title: "Grammars", Singular: "grammar", Order: "id", Desc: "Sentences people may say, one file for each language or site.", Show: s.editor, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "lang", Label: "Language", Type: "select", Options: []string{"en-US", "en-GB", "en-IN", "de-DE", "es-ES", "fr-FR", "bn-BD"}, Default: "en-US", List: true, Help: "Used by the speech recognition of the console."},
			{Name: "threshold", Label: "Lowest confidence, in percent", Type: "number", Default: "75", List: true, Help: "100 accepts exact sentences only. Below 50 is not useful."},
			{Name: "draft", Label: "Sentences", Type: "textarea", Required: true, Help: "Start with [IntentName], then one sentence per line."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		}, Check: func(_ *ctx, r Row) error {
			if t := r.I("threshold"); t < 50 || t > 100 {
				return platform.UserError("The lowest confidence is between 50 and 100.")
			}
			if len(r.S("draft")) > 200000 {
				return platform.UserError("The grammar is longer than 200,000 characters.")
			}
			return nil
		}},
		{Key: "wordlists", Title: "Word lists", Singular: "word list", Order: "name", Desc: "Names you use in sentences as $name. Publish a grammar again after a change.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true, Help: "Small letters, digits and _. Use it as $rooms in a sentence."},
			{Name: "words", Label: "Values, one per line", Type: "textarea", Required: true, List: true, Help: "Write living room:lounge to receive lounge when somebody says living room."},
		}, Check: func(c *ctx, r Row) error {
			if !grammar.SlotName(r.S("name")) {
				return platform.UserError("Use small letters, digits and _ for the name.")
			}
			if s.a.DB.Int("SELECT COUNT(*) FROM wordlists WHERE workspace_id=? AND name=? AND id<>?", c.WSID(), r.S("name"), r.I("id")) > 0 {
				return platform.UserError("A word list with this name exists.")
			}
			_, errs := grammar.Compile("[X]\ngo $"+r.S("name"), map[string][]string{r.S("name"): lines(r.S("words"))})
			if len(errs) > 0 {
				return platform.UserError(errs[0].Text)
			}
			return nil
		}},
		{Key: "sentences", Title: "Test sentences", Singular: "test sentence", Desc: "Sentences that must keep working. They are checked before a grammar is published.", Fields: []platform.Field{
			{Name: "text", Label: "Sentence", Type: "text", Required: true, List: true},
			{Name: "grammar_id", Label: "Grammar", Type: "ref", Ref: "grammars", Required: true, List: true},
			{Name: "intent", Label: "Expected intent", Type: "text", List: true, Help: "Leave empty when nothing should be recognised."},
			{Name: "expect", Label: "Expected slots", Type: "text", List: true, Help: "For example: room=kitchen, state=on"},
		}, Check: func(_ *ctx, r Row) error {
			_, err := pairs(r.S("expect"))
			return err
		}},
		{Key: "handlers", Title: "Handlers", Singular: "handler", Write: "manager", Order: "id", Desc: "What happens when an intent is recognised.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "intent", Label: "Intent", Type: "text", Required: true, List: true, Help: "The exact name, or * for every intent without its own handler."},
			{Name: "url", Label: "Send to", Type: "url", List: true, Help: "Receives JSON by POST. A “speech” text in the answer is spoken. Leave empty to only use the sentence below."},
			{Name: "secret", Label: "Signing secret", Type: "secret", Help: "Adds an X-Signature header: HMAC-SHA256 of the body."},
			{Name: "speech", Label: "Answer", Type: "text", Help: "Used when the service sends no text. Slots can be used, such as: The {room} light is {state}."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		}, Check: func(_ *ctx, r Row) error {
			if r.S("url") == "" && r.S("speech") == "" {
				return platform.UserError("Enter an address, an answer or both.")
			}
			return nil
		}},
	}
}

func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func pairs(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			return nil, platform.UserError("Write the slots as name=value, separated by commas.")
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out, nil
}

func (s *service) lists(ws int64) map[string][]string {
	rs, _ := s.a.DB.All("SELECT name,words FROM wordlists WHERE workspace_id=?", ws)
	out := map[string][]string{}
	for _, r := range rs {
		out[r.S("name")] = lines(r.S("words"))
	}
	return out
}

// problem is something the check found.
type problem struct {
	Line  int
	Text  string
	Block bool // prevents publishing
}

type report struct {
	G        *grammar.Grammar
	Problems []problem
	Blocked  bool
	Intents  []Row
	Passed   int
	Tests    int
}

// check compiles a text, runs the test sentences and looks for overlapping intents.
func (s *service) check(g Row, text string) report {
	ws := g.I("workspace_id")
	gr, errs := grammar.Compile(text, s.lists(ws))
	rep := report{G: gr}
	for _, e := range errs {
		rep.Problems = append(rep.Problems, problem{e.Line, e.Text, true})
	}
	rep.Blocked = len(errs) > 0
	if gr == nil {
		return rep
	}
	th := float64(g.I("threshold")) / 100
	ts, _ := s.a.DB.All("SELECT * FROM sentences WHERE workspace_id=? AND grammar_id=? ORDER BY id", ws, g.I("id"))
	rep.Tests = len(ts)
	for _, t := range ts {
		if msg := verify(gr, t, th); msg != "" {
			rep.Problems, rep.Blocked = append(rep.Problems, problem{0, "“" + t.S("text") + "”: " + msg, true}), true
		} else {
			rep.Passed++
		}
	}
	// the same choices every time, so that a report can be compared with the last one
	rnd, until := rand.New(rand.NewPCG(1, 2)), time.Now().Add(2*time.Second)
	for _, in := range gr.Intents {
		ex, clash := []string{}, map[string]string{}
		for i := range 60 {
			t := in.Sample(rnd.IntN)
			if i < 3 && !slices.Contains(ex, t) {
				ex = append(ex, t)
			}
			if time.Now().After(until) {
				continue
			}
			if r := gr.Match(t, 1); r != nil {
				for _, o := range append(r.Also, r.Intent) {
					if o != in.Name && clash[o] == "" {
						clash[o] = t
					}
				}
			}
		}
		for _, o := range gr.Intents {
			if t := clash[o.Name]; t != "" && o.Name > in.Name {
				rep.Problems = append(rep.Problems, problem{0, in.Name + " and " + o.Name + " both accept “" + t + "”.", false})
			}
		}
		rep.Intents = append(rep.Intents, Row{"name": in.Name, "count": in.Count(), "tags": in.Tags, "examples": ex, "lines": len(in.Lines)})
	}
	return rep
}

func verify(g *grammar.Grammar, t Row, threshold float64) string {
	r := g.Match(t.S("text"), threshold)
	want := t.S("intent")
	switch {
	case r == nil && want == "":
		return ""
	case r == nil:
		return "nothing was recognised, expected " + want + "."
	case want == "":
		return "recognised as " + r.Intent + ", expected nothing."
	case r.Intent != want:
		return "recognised as " + r.Intent + ", expected " + want + "."
	}
	exp, _ := pairs(t.S("expect"))
	got := r.Values()
	for _, k := range sorted(exp) {
		if !strings.EqualFold(got[k], exp[k]) {
			return fmt.Sprintf("%s is “%s”, expected “%s”.", k, got[k], exp[k])
		}
	}
	return ""
}

func sorted(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// publish stores the draft as a new version and makes it answer.
func (s *service) publish(g Row, author string) (int64, error) {
	if s.check(g, g.S("draft")).Blocked {
		return 0, platform.UserError("Solve the problems first. Nothing was published.")
	}
	b, err := json.Marshal(s.lists(g.I("workspace_id")))
	if err != nil {
		return 0, err
	}
	n := s.a.DB.Int("SELECT COALESCE(MAX(n),0)+1 FROM versions WHERE grammar_id=?", g.I("id"))
	if _, err := s.a.DB.Insert("versions", Row{"workspace_id": g.I("workspace_id"), "grammar_id": g.I("id"), "n": n, "text": g.S("draft"), "lists": string(b), "author": author, "created_at": platform.Now()}); err != nil {
		return 0, err
	}
	_, err = s.a.DB.Run("UPDATE grammars SET live=? WHERE id=?", n, g.I("id"))
	return n, err
}

// published returns the compiled live version, or nil.
func (s *service) published(g Row) *grammar.Grammar {
	id, n := g.I("id"), g.I("live")
	if n == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if x, ok := s.m[id]; ok && x.version == n {
		return x.g
	}
	v, err := s.a.DB.One("SELECT * FROM versions WHERE grammar_id=? AND n=?", id, n)
	if err != nil || v == nil {
		return nil
	}
	lists := map[string][]string{}
	_ = json.Unmarshal([]byte(v.S("lists")), &lists)
	gr, errs := grammar.Compile(v.S("text"), lists)
	if len(errs) > 0 {
		slog.Error("published grammar", "id", id, "version", n, "err", errs[0])
		return nil
	}
	if len(s.m) > 500 {
		clear(s.m)
	}
	s.m[id] = live{n, gr}
	return gr
}

const lights = `# Lights
[SetLight]
where = [in the | the] ($rooms){room}
(turn | switch) (on | off){state} <where> light[s]
(turn | switch) <where> light[s] (on | off){state}

[DimLight]
(set | dim) <SetLight.where> light[s] to (0..100){level} [percent]

[ReadTemperature]
what is the temperature <SetLight.where>
how (warm | cold) is it <SetLight.where>

[SetTimer]
(set | start) a timer for (1..90){minutes} minute[s]

[AllOff]
(good night | everything off)
`

func (s *service) starter(ws, owner int64) error {
	base := func(r Row) Row {
		r["workspace_id"], r["created_by"], r["created_at"] = ws, owner, platform.Now()
		return r
	}
	if _, err := s.a.DB.Insert("wordlists", base(Row{"name": "rooms", "words": "kitchen\nliving room:lounge\nbedroom\n(kids | children's) room:nursery"})); err != nil {
		return err
	}
	id, err := s.a.DB.Insert("grammars", base(Row{"name": "Home", "lang": "en-US", "threshold": 75, "draft": lights, "status": "active"}))
	if err != nil {
		return err
	}
	for _, h := range [][3]string{{"Light", "SetLight", "The {room} light is {state}."}, {"Dimmer", "DimLight", "{room} is at {level} percent."}, {"Timer", "SetTimer", "{minutes} minutes, starting now."}, {"Good night", "AllOff", "Everything is off."}} {
		if _, err := s.a.DB.Insert("handlers", base(Row{"name": h[0], "intent": h[1], "speech": h[2], "status": "active"})); err != nil {
			return err
		}
	}
	for _, t := range [][3]string{{"turn on the kitchen light", "SetLight", "room=kitchen, state=on"}, {"switch the living room lights off", "SetLight", "room=lounge, state=off"}, {"dim the bedroom light to thirty five percent", "DimLight", "room=bedroom, level=35"}, {"what a lovely day", "", ""}} {
		if _, err := s.a.DB.Insert("sentences", base(Row{"text": t[0], "intent": t[1], "expect": t[2], "grammar_id": id})); err != nil {
			return err
		}
	}
	g, err := s.a.DB.One("SELECT * FROM grammars WHERE id=?", id)
	if err != nil {
		return err
	}
	_, err = s.publish(g, "Setup")
	return err
}

// Seed adds sample records for the demo.
func Seed(a *platform.App, ws, owner int64) error {
	s := &service{a: a, m: map[int64]live{}}
	if err := s.starter(ws, owner); err != nil {
		return err
	}
	g, err := a.DB.One("SELECT * FROM grammars WHERE workspace_id=?", ws)
	if err != nil {
		return err
	}
	w, err := a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return err
	}
	for i, t := range []string{"good night", "set a timer for twelve minutes", "how warm is it in the bedroom", "play some jazz", "switch off the children's room light", "dim the living room light to forty percent", "please turn on the kitchin lights"} {
		if _, err := s.hear(context.Background(), w, g, t, []string{"hallway", "kitchen", "bedroom"}[i%3]); err != nil {
			return err
		}
	}
	id, err := a.DB.Insert("grammars", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": "Workshop", "lang": "en-GB", "threshold": 80, "status": "active", "draft": "[Vacuum]\n(start | stop){do} the (vacuum | extractor)\n\n[Saw]\n(start | stop){do} the $machines\n"})
	if err != nil {
		return err
	}
	_, err = a.DB.Insert("sentences", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "text": "stop the vacuum", "intent": "Vacuum", "expect": "do=stop", "grammar_id": id})
	return err
}

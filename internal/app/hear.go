package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/imranbru99/rhasspy-alternative-source-code/internal/agent"
	"github.com/imranbru99/rhasspy-alternative-source-code/internal/grammar"
	"github.com/imranbru99/rhasspy-alternative-source-code/internal/platform"
)

var blank = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// Speech fills the slots into an answer.
func Speech(t string, slots map[string]string) string {
	out := strings.TrimSpace(blank.ReplaceAllStringFunc(t, func(m string) string { return slots[m[1:len(m)-1]] }))
	if r := []rune(out); len(r) > 0 {
		return strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return out
}

// hear recognises a sentence, runs its handler, stores and announces the result.
func (s *service) hear(c context.Context, ws, g Row, said, site string) (Row, error) {
	said, wid := strings.TrimSpace(said), ws.I("id")
	if said == "" || len(said) > 500 {
		return nil, platform.UserError("Send a sentence of up to 500 characters.")
	}
	if len(site) > 60 {
		return nil, platform.UserError("The site name is longer than 60 characters.")
	}
	if err := s.a.CheckQuota(wid, "commands"); err != nil {
		return nil, err
	}
	gr := s.published(g)
	if gr == nil {
		return nil, platform.UserError("Publish the grammar " + g.S("name") + " first.")
	}
	s.a.Meter(wid, "commands", 1)
	at := time.Now()
	r := gr.Match(said, float64(g.I("threshold"))/100)
	ms := time.Since(at).Microseconds()
	out := Row{"text": said, "intent": "", "confidence": 0.0, "slots": map[string]string{}, "grammar": g.S("name"), "version": g.I("live"), "site": site, "speech": "", "status": "unknown", "micros": ms}
	rec := Row{"workspace_id": wid, "grammar_id": g.I("id"), "said": said, "site": site, "status": "unknown", "millis": ms, "created_at": platform.Now()}
	if r != nil {
		b, _ := json.Marshal(r.Slots)
		out["intent"], out["confidence"], out["slots"], out["normalized"], out["tokens"], out["status"] = r.Intent, r.Confidence, r.Values(), r.Text, r.Tokens, "recognised"
		rec["intent"], rec["confidence"], rec["slots"], rec["status"] = r.Intent, int64(r.Confidence*100+.5), string(b), "recognised"
		h, _ := s.a.DB.One("SELECT * FROM handlers WHERE workspace_id=? AND status='active' AND (intent=? OR intent='*') ORDER BY intent='*', id LIMIT 1", wid, r.Intent)
		if h != nil {
			sp, err := s.handle(c, h, r, out)
			rec["handled"], out["status"], out["handler"] = h.S("name"), "handled", h.S("name")
			if err != nil {
				slog.Warn("handler failed", "handler", h.I("id"), "err", err)
				out["status"], sp = "failed", ""
				out["error"] = err.Error()
			}
			out["speech"], rec["reply"], rec["status"] = sp, sp, out["status"]
			if err != nil {
				rec["reply"] = err.Error()
			}
		}
	}
	id, err := s.a.DB.Insert("commands", rec)
	if err != nil {
		return nil, err
	}
	out["id"] = id
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", wid), "command", out)
	return out, nil
}

func (s *service) handle(c context.Context, h Row, r *grammar.Result, body Row) (string, error) {
	fallback := Speech(h.S("speech"), r.Values())
	if h.S("url") == "" {
		return fallback, nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	c, cancel := context.WithTimeout(c, 10*time.Second)
	defer cancel()
	rq, err := http.NewRequestWithContext(c, "POST", h.S("url"), bytes.NewReader(b))
	if err != nil {
		return "", errors.New("the address is not valid")
	}
	rq.Header.Set("Content-Type", "application/json")
	if k := s.a.Open(h.S("secret")); k != "" {
		m := hmac.New(sha256.New, []byte(k))
		m.Write(b)
		rq.Header.Set("X-Signature", hex.EncodeToString(m.Sum(nil)))
	}
	rs, err := agent.Client(s.a.Cfg.AllowPrivateNet, 10*time.Second).Do(rq)
	if err != nil {
		return "", errors.New("the service could not be reached") // the address may contain a key
	}
	defer rs.Body.Close()
	if rs.StatusCode >= 300 {
		return "", fmt.Errorf("the service answered with status %d", rs.StatusCode)
	}
	var in struct {
		Speech string `json:"speech"`
	}
	b, _ = io.ReadAll(io.LimitReader(rs.Body, 1<<18))
	_ = json.Unmarshal(b, &in)
	if in.Speech = platform.Trunc(1000, strings.TrimSpace(in.Speech)); in.Speech != "" {
		return in.Speech, nil
	}
	return fallback, nil
}

// pick finds a published grammar by name or number; empty takes the first one.
func (s *service) pick(ws int64, name string) (Row, error) {
	g, err := s.a.DB.One("SELECT * FROM grammars WHERE workspace_id=?1 AND status='active' AND live>0 AND (?2='' OR lower(name)=lower(?2) OR CAST(id AS TEXT)=?2) ORDER BY id LIMIT 1", ws, name)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, platform.UserError("There is no published grammar with this name.")
	}
	return g, nil
}

func (s *service) recent(ws, n int64, status string) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT c.*,g.name AS grammar FROM commands c LEFT JOIN grammars g ON g.id=c.grammar_id WHERE c.workspace_id=?1 AND (?2='' OR c.status=?2) ORDER BY c.id DESC LIMIT ?3", ws, status, n)
	for _, r := range rs {
		var sl []grammar.Slot
		_ = json.Unmarshal([]byte(r.S("slots")), &sl)
		r["Slots"] = sl
	}
	return rs, err
}

func (s *service) console(c *ctx) (string, Row, error) {
	gs, err := s.a.DB.All("SELECT * FROM grammars WHERE workspace_id=? AND status='active' AND live>0 ORDER BY id", c.WSID())
	if err != nil {
		return "", nil, err
	}
	rs, err := s.recent(c.WSID(), 8, "")
	if err != nil {
		return "", nil, err
	}
	var ex []string
	if len(gs) > 0 {
		if g := s.published(gs[0]); g != nil {
			for i, in := range g.Intents {
				if i < 5 {
					ex = append(ex, in.Sample(func(n int) int { return i % n }))
				}
			}
		}
	}
	return "dash", Row{"Title": "Console", "Grammars": gs, "Recent": rs, "Examples": ex}, nil
}

func (s *service) editor(c *ctx, g Row) error {
	vs, err := s.a.DB.All("SELECT n,author,created_at FROM versions WHERE grammar_id=? ORDER BY n DESC LIMIT 30", g.I("id"))
	if err != nil {
		return err
	}
	cur, _ := s.a.DB.One("SELECT text,lists FROM versions WHERE grammar_id=? AND n=?", g.I("id"), g.I("live"))
	b, _ := json.Marshal(s.lists(c.WSID()))
	ls, _ := s.a.DB.All("SELECT id,name,words FROM wordlists WHERE workspace_id=? ORDER BY name", c.WSID())
	return c.Render("grammar", Row{"Title": g.S("name"), "G": g, "Rep": s.check(g, g.S("draft")), "Versions": vs, "Changed": cur == nil || cur.S("text") != g.S("draft") || cur.S("lists") != string(b), "Lists": ls})
}

func (s *service) routes() {
	a := s.a
	grammarOf := func(c *ctx) (Row, error) { return a.Record("grammars", c.WSID(), c.ID("id")) }
	a.Member("POST /app/hear", "editor", func(c *ctx) error {
		g, err := s.pick(c.WSID(), c.F("grammar"))
		if err != nil {
			return s.answer(c, nil, err)
		}
		r, err := s.hear(c.R.Context(), c.WS, g, c.F("text"), "console")
		return s.answer(c, r, err)
	})
	a.Member("POST /app/grammars/{id}/draft", "editor", func(c *ctx) error {
		g, err := grammarOf(c)
		if err != nil {
			return err
		}
		t := strings.ReplaceAll(c.R.FormValue("draft"), "\r", "")
		if len(t) > 200000 {
			return platform.UserError("The grammar is longer than 200,000 characters.")
		}
		if _, err := a.DB.Run("UPDATE grammars SET draft=?,updated_at=? WHERE id=?", t, platform.Now(), g.I("id")); err != nil {
			return err
		}
		if c.F("publish") != "" {
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			g["draft"] = t
			n, err := s.publish(g, c.User.S("name"))
			if err != nil {
				return err
			}
			c.Audit("grammars.publish", fmt.Sprintf("%s, version %d", g.S("name"), n))
			return c.Go("/app/grammars/"+g.S("id"), fmt.Sprintf("Version %d answers now.", n))
		}
		return c.Go("/app/grammars/"+g.S("id"), "Draft saved.")
	})
	a.Member("GET /app/grammars/{id}/versions/{n}", "viewer", func(c *ctx) error {
		g, err := grammarOf(c)
		if err != nil {
			return err
		}
		v, err := a.DB.One("SELECT * FROM versions WHERE grammar_id=? AND n=?", g.I("id"), c.ID("n"))
		if err != nil {
			return err
		}
		if v == nil {
			return platform.ErrNotFound
		}
		return c.Render("version", Row{"Title": fmt.Sprintf("%s, version %d", g.S("name"), v.I("n")), "G": g, "V": v})
	})
	a.Member("POST /app/grammars/{id}/versions/{n}", "manager", func(c *ctx) error {
		g, err := grammarOf(c)
		if err != nil {
			return err
		}
		v, _ := a.DB.One("SELECT * FROM versions WHERE grammar_id=? AND n=?", g.I("id"), c.ID("n"))
		if v == nil {
			return platform.ErrNotFound
		}
		if c.F("to") == "draft" {
			_, err = a.DB.Run("UPDATE grammars SET draft=? WHERE id=?", v.S("text"), g.I("id"))
			if err != nil {
				return err
			}
			return c.Go("/app/grammars/"+g.S("id"), "Copied to the draft.")
		}
		if _, err = a.DB.Run("UPDATE grammars SET live=? WHERE id=?", v.I("n"), g.I("id")); err != nil {
			return err
		}
		c.Audit("grammars.publish", fmt.Sprintf("%s, back to version %d", g.S("name"), v.I("n")))
		return c.Go("/app/grammars/"+g.S("id"), fmt.Sprintf("Version %d answers now.", v.I("n")))
	})
	a.Member("GET /app/commands", "viewer", func(c *ctx) error {
		rs, err := s.recent(c.WSID(), 100, c.F("status"))
		if err != nil {
			return err
		}
		return c.Render("commands", Row{"Title": "Commands", "Rows": rs, "Status": c.F("status"), "Statuses": []string{"handled", "recognised", "unknown", "failed"}, "Chart": a.Daily("commands", "workspace_id=? AND created_at>?", 14, c.WSID(), platform.Now()-14*86400)})
	})
	a.Member("POST /app/commands/clear", "manager", func(c *ctx) error {
		if _, err := a.DB.Run("DELETE FROM commands WHERE workspace_id=?", c.WSID()); err != nil {
			return err
		}
		c.Audit("commands.clear", "")
		return c.Go("/app/commands", "The log is empty.")
	})
	a.Member("POST /app/commands/{id}/keep", "editor", func(c *ctx) error {
		r, err := a.Record("commands", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		var sl []grammar.Slot
		_ = json.Unmarshal([]byte(r.S("slots")), &sl)
		ex := []string{}
		for _, x := range sl {
			if !strings.ContainsAny(x.Value, ",=") {
				ex = append(ex, x.Name+"="+x.Value)
			}
		}
		if a.DB.Int("SELECT COUNT(*) FROM sentences WHERE workspace_id=? AND grammar_id=? AND lower(text)=lower(?)", c.WSID(), r.I("grammar_id"), r.S("said")) > 0 {
			return platform.UserError("This sentence is already a test.")
		}
		if _, err := a.DB.Insert("sentences", Row{"workspace_id": c.WSID(), "created_by": c.UID(), "created_at": platform.Now(), "text": r.S("said"), "intent": r.S("intent"), "expect": strings.Join(ex, ", "), "grammar_id": r.I("grammar_id")}); err != nil {
			return err
		}
		return c.Go("/app/commands", "Added to the test sentences.")
	})
	type request struct {
		Text, Grammar, Site string
		Dry                 bool
	}
	a.API("POST /api/v1/recognize", "editor", func(c *ctx) error {
		var in request
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return platform.UserError("Send a JSON object with text.")
		}
		g, err := s.pick(c.WSID(), in.Grammar)
		if err != nil {
			return err
		}
		if in.Dry {
			gr := s.published(g)
			if gr == nil {
				return platform.UserError("This grammar cannot be used. Publish it again.")
			}
			return c.JSON(200, gr.Match(in.Text, float64(g.I("threshold"))/100))
		}
		r, err := s.hear(c.R.Context(), c.WS, g, in.Text, in.Site)
		if err != nil {
			return err
		}
		return c.JSON(200, r)
	})
	a.API("GET /api/v1/stream", "viewer", func(c *ctx) error {
		a.Hub.Stream(c.W, c.R, fmt.Sprintf("ws:%d", c.WSID()))
		return nil
	})
}

// answer replies with JSON to scripts and with a page to plain forms.
func (s *service) answer(c *ctx, r Row, err error) error {
	if !strings.Contains(c.R.Header.Get("Accept"), "application/json") {
		if err != nil {
			return err
		}
		return c.Go("/app", "")
	}
	if ue := platform.UserError(""); errors.As(err, &ue) {
		return c.JSON(422, Row{"error": ue.Error()})
	} else if err != nil {
		return err
	}
	return c.JSON(200, r)
}

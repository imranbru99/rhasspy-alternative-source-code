package grammar

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

const home = `# lights
[SetLight]
place = ($rooms){room}
(turn | switch) (on | off){state} [the] <place> light[s]
(turn | switch) [the] <place> light[s] (on | off){state}

[Dim]
set [the] <SetLight.place> light to (0..100){level} [percent]
make it (dark:5 | bright:(100)){level}

[Volume]
(louder){step:up}
volume twenty five{ignored}
play channel twenty one`

var rooms = map[string][]string{"rooms": {"kitchen", "living room:lounge", "(kids | children's) room:nursery"}}

func TestMatch(t *testing.T) {
	g, errs := Compile(home, rooms)
	if errs != nil {
		t.Fatal(errs)
	}
	for in, want := range map[string]string{
		"Turn on the kitchen light":            "SetLight 1.00 map[room:kitchen state:on]",
		"switch the living room lights off":    "SetLight 1.00 map[room:lounge state:off]",
		"turn on the children’s room light":    "SetLight 1.00 map[room:nursery state:on]",
		"turn on the kitchin light":            "SetLight 0.93 map[room:kitchen state:on]",
		"please turn on the kitchen light":     "SetLight 0.85 map[room:kitchen state:on]",
		"set the kitchen light to forty two":   "Dim 1.00 map[level:42 room:kitchen]",
		"set the kitchen light to one hundred": "Dim 1.00 map[level:100 room:kitchen]",
		"make it bright":                       "Dim 1.00 map[level:100]",
		"louder":                               "Volume 1.00 map[step:up]",
		"play channel 21":                      "Volume 1.00 map[]",
		"play channel twenty one":              "Volume 1.00 map[]",
		"set the kitchen light to 142":         "",
		"what a nice day":                      "",
		"":                                     "",
	} {
		got := ""
		if r := g.Match(in, 0.7); r != nil {
			got = fmt.Sprintf("%s %.2f %v", r.Intent, r.Confidence, r.Values())
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	r := g.Match("please turn on the livng room light", 0.6)
	if r.Text != "turn on the lounge light" || r.Tokens[0].Note != "extra" || r.Tokens[4].Slot != "room" || r.Tokens[4].Note != "living" || r.Slots[1].Raw != "livng room" {
		t.Errorf("%+v", r)
	}
	if n := g.Intents[0].Count(); n != 2*2*2*4*2*2 {
		t.Error(n)
	}
	if strings.Join(g.Intents[1].Tags, ",") != "room,level" {
		t.Error(g.Intents[1].Tags)
	}
}

// Every sentence a grammar can produce has to be recognised with full confidence.
func TestSamples(t *testing.T) {
	g, _ := Compile(home, rooms)
	for _, in := range g.Intents {
		for range 300 {
			s := in.Sample(rand.IntN)
			if r := g.Match(s, 0.7); r == nil || r.Intent != in.Name || r.Confidence != 1 {
				t.Fatalf("%s: %q gives %+v", in.Name, s, r)
			}
		}
	}
}

func TestErrors(t *testing.T) {
	for text, want := range map[string]string{
		"hello":                             "Line 1: Start with",
		"[A]\nturn (on":                     "Line 2: “)” is missing.",
		"[A]\nturn on)":                     "Line 2: Unexpected “)” at position 8.",
		"[A]\n\\[please]":                   "Line 2: This sentence can be empty",
		"[A]\nx = <y> a\ny = <x> b\ngo <x>": "Line 4: The rule <x> refers to itself.",
		"[A]\ngo $nope":                     "Line 2: There is no word list called $nope.",
		"[A]\ngo <nope>":                    "Line 2: There is no rule called <nope>.",
		"[A]\ngo {Bad Tag}":                 "Line 2: Unexpected “{”",
		"[A]\ngo{Bad Tag}":                  "Line 2: A tag such as {room}",
		"[A]\nset 9..1":                     "Line 2: “9..1” is not a range",
		"[A]\ngo ()":                        "Line 2: A group or an alternative is empty.",
		"[A]":                               "The intent A has no sentences.",
		"[A]\nb\n[a]\nc":                    "Line 3: The intent a exists twice.",
		"":                                  "Add an intent",
	} {
		_, errs := Compile(text, nil)
		if len(errs) == 0 || !strings.HasPrefix(errs[0].Error(), want) {
			t.Errorf("%q: got %v, want %q", text, errs, want)
		}
	}
}

func TestAlso(t *testing.T) {
	g, _ := Compile("[A]\nopen it\n[B]\nopen (it | that)", nil)
	if r := g.Match("open it", 0.7); len(r.Also) != 1 || r.Also[0] != "B" {
		t.Errorf("%+v", r)
	}
}

func TestLarge(t *testing.T) {
	vals := []string{}
	for i := range 3000 {
		vals = append(vals, fmt.Sprintf("song number%dx track%dy", i, i))
	}
	g, errs := Compile("[Play]\nplay ($songs){song} [now]", map[string][]string{"songs": vals})
	if errs != nil {
		t.Fatal(errs)
	}
	at := time.Now()
	if r := g.Match("play song number2222x track2222y now please", 0.7); r == nil || r.Values()["song"] != "song number2222x track2222y" {
		t.Error(r)
	}
	if d := time.Since(at); d > 2*time.Second {
		t.Error("slow", d)
	} else {
		t.Log(d)
	}
	if _, errs := Compile("[A]\n(a | b) "+strings.Repeat("($songs) ", 9), map[string][]string{"songs": vals}); errs == nil {
		t.Error("too large a grammar was accepted")
	}
}

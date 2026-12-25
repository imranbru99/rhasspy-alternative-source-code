// Package app contains the product modules.
package app

import "github.com/imranbru99/rhasspy-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Parley", Tagline: "Voice commands you can write down",
	Description: "Parley is a self-hosted voice command server. Write the sentences people may say in a compact grammar, get intents and slots back as JSON, and send them to your own services. No cloud and no training.",
	Repo:        "https://github.com/imranbru99/rhasspy-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "code", Title: "One grammar file", Text: "Alternatives, optional words, rules, word lists and number ranges describe thousands of sentences in a few lines."},
		{Icon: "check", Title: "Errors before you publish", Text: "Mistakes show their line. Overlapping intents are found by trying real sentences, not by surprise in the living room."},
		{Icon: "bolt", Title: "Intents to your services", Text: "Each command is posted as signed JSON. The answer of your service can be spoken."},
		{Icon: "shield", Title: "Test sentences", Text: "Keep the sentences that must work. A version that breaks one of them cannot be published."},
		{Icon: "layers", Title: "Versions", Text: "Work on a draft while the published version answers. Go back to any earlier version."},
		{Icon: "plug", Title: "Text in, JSON out", Text: "Use any speech recogniser. Send its text with one request, or listen to the live event stream."},
	},
	FAQ: []platform.QA{
		{Q: "Does Parley recognise speech?", A: "The console uses the speech recognition of your browser. Devices send text, so you can use any offline recogniser you like in front of Parley."},
		{Q: "Is the understanding done by a language model?", A: "No. Your grammar decides. The same sentence always gives the same result, usually within a few milliseconds."},
		{Q: "What if somebody says it a little differently?", A: "Extra words, a missing word and small spelling errors lower the confidence. You choose the lowest value that still counts."},
		{Q: "Which languages work?", A: "Any language with spaces between words. Number words such as “twenty five” are understood in English; other languages can use digits or a word list."},
		{Q: "Is Parley the same as Rhasspy?", A: "No. It is an independent project with its own code and has no connection to the Rhasspy project. The way of writing templates will look familiar."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Whisper", Blurb: "For one home.", Limits: map[string]int64{"commands": 2000, "seats": 3}, Perks: []string{"2,000 commands a month", "Unlimited grammars", "3 seats"}},
		{Key: "maker", Name: "Voice", Blurb: "For installers and small products.", Price: 1900, Limits: map[string]int64{"commands": 100000, "seats": 10}, Perks: []string{"100,000 commands a month", "Unlimited grammars", "10 seats"}},
		{Key: "fleet", Name: "Choir", Blurb: "For many sites.", Price: 11900, Limits: map[string]int64{"commands": -1, "seats": -1}, Perks: []string{"Unlimited commands", "Unlimited grammars", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/grammars", Label: "Grammars", Icon: "code", Min: "viewer"}, {Href: "/app/wordlists", Label: "Word lists", Icon: "list", Min: "viewer"}, {Href: "/app/sentences", Label: "Test sentences", Icon: "check", Min: "viewer"}, {Href: "/app/handlers", Label: "Handlers", Icon: "bolt", Min: "viewer"}, {Href: "/app/commands", Label: "Commands", Icon: "chat", Min: "viewer"},
	},
	Metrics: map[string]string{"commands": "commands"},
	Post: platform.Post{Title: "A small grammar is a good grammar", Summary: "Voice commands work best when you can read them all.",
		Body: "It is easy to write a rule that accepts almost everything. It is hard to live with it, because it also accepts the television.\n\nWrite down the sentences you really want, group them by what they do and stop there. Use optional words for politeness and lists for rooms and things. When two rules could match the same sentence, change one of them now and not on the day it goes wrong.\n\nParley checks the file before you publish it, and test sentences show whether yesterday's commands still work today."},
	About:     []string{"A parley is a talk with clear terms. Voice commands deserve the same.", "Parley is for people who want to know exactly what their assistant understands, and why."},
	DocsIntro: "Write a grammar, send text and receive intents.",
}

<p align="center"><img src="web/static/icon.svg" width="72" alt="Parley logo"></p>
<h1 align="center">Parley: Rhasspy alternative in Go</h1>
<p align="center">A self-hosted voice command server: sentence grammars in, intents and slots out, signed JSON to your services.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![Grammar editor with checks, intents and versions](docs/screenshots/grammar.jpg)

## What it does

Write the sentences people may say in a compact grammar. Send Parley a sentence from any speech recogniser, and it returns the intent and its slots as JSON, usually within a few milliseconds and without any training.

- **Grammar language**: alternatives, optional words, slots, replacements, rules, word lists and number ranges
- **Editor with checks**: errors with line numbers, number of sentences per intent, samples and overlapping intents
- **Test sentences**: a version that breaks one of them cannot be published
- **Versions**: edit a draft while the published version answers, and go back at any time
- **Tolerant matching**: extra words, a missing word and small spelling errors lower the confidence; you set the limit
- **Handlers**: signed JSON to your address, answers from your service or from a sentence with slots
- **Live event stream** for home automation and dashboards
- **Console** with microphone that shows how each word was read
- **Several grammars** for languages and sites

Parley works with text. The console uses the speech recognition of Chrome, Edge or Safari, and some browsers send the sound to their maker's servers. For offline use, put a local recogniser in front of the API. English number words are understood; other languages can use digits or word lists.

## A grammar

```text
[SetLight]
where = [in the | the] ($rooms){room}
(turn | switch) (on | off){state} <where> light[s]

[DimLight]
(set | dim) <SetLight.where> light[s] to (0..100){level} [percent]
```

## Screenshots

| Console | Mistakes show their line |
| --- | --- |
| ![Console with a recognised sentence](docs/screenshots/console.jpg) | ![An error in a grammar](docs/screenshots/broken.jpg) |

| Test sentences | Word lists |
| --- | --- |
| ![Test sentences](docs/screenshots/sentences.jpg) | ![Word lists](docs/screenshots/wordlists.jpg) |

| Commands | Public site |
| --- | --- |
| ![Command log](docs/screenshots/commands.jpg) | ![Home page](docs/screenshots/home.jpg) |

| Console on a phone | Editor on a phone |
| --- | --- |
| <img src="docs/screenshots/mobile.jpg" width="260" alt="Console on a phone"> | <img src="docs/screenshots/gm.jpg" width="260" alt="Grammar editor on a phone"> |

## API example

```bash
curl -X POST http://127.0.0.1:8080/api/v1/recognize \
  -H "Authorization: Bearer $API_KEY" \
  -d '{"text": "switch the living room lights off", "site": "hallway"}'
```

```json
{"intent": "SetLight", "confidence": 1, "slots": {"room": "lounge", "state": "off"}, "status": "handled", "speech": "The lounge light is off."}
```

Follow every command live with `curl -N http://127.0.0.1:8080/api/v1/stream -H "Authorization: Bearer $API_KEY"`. Handlers on your own network need `ALLOW_PRIVATE_NETWORK=true`.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/rhasspy-alternative-source-code.git
cd rhasspy-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Private addresses

Set `ALLOW_PRIVATE_NETWORK=true` to let the server call addresses on your own network. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       network client that blocks private addresses
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

Parley is an independent project with its own code and design. It is not affiliated with, endorsed by or derived from Rhasspy or its authors. That name is used only to describe the kind of software this is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99

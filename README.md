# EasyDNS Web

**Samodzielny panel administracyjny WWW dla EasyDNS**, napisany w Go. Panel jest osobnym projektem i osobną usługą `easydns-ui.service`; **nie zastępuje serwera DNS**, nie jest dodawany do pakietu Rust EasyDNS i nie zmienia jego REST API.

![EasyDNS OLED operator dashboard — render działającego UI na danych DEMO](design/screenshots/overview-demo.png)

## Zakres i wygląd

Wygląd bazuje na zaakceptowanych makietach RustProxy-inspired / **OLED**: niemal czarne tło, grafitowe panele, niewidoczne gradienty (brak), cienkie obramowania, kompaktowe tabele, płaskie przyciski, linie telemetryczne w cyjanie i bursztynie, oszczędne wskaźniki kolorów. Zamiast generowanego logotypu: **napis EasyDNS**. Bez `API v1` w górnym pasku, fikcyjnych klastrów ani ozdobników.

Dostarczone są **oryginalne, zaakceptowane makiety 5 głównych ekranów** w `design/reference/` oraz **28 zrzutów faktycznie wyrenderowanych stron** w `design/screenshots/*-demo.png`. Zrzuty przedstawiają wyłącznie dane testowe; rzeczywisty panel pokazuje to, co zwróci podłączony EasyDNS. Kształt widoków jest zgodny z kierunkiem makiet, ale nie jest odtwarzaniem fikcyjnych przycisków ani danych piksel w piksel.

Panel zawiera: Overview, Zones, Zone Details, Records (create/edit/delete + serial conflict), tworzenie stref z NS lub pełnego zone file, transfers history, secondary synchronization, NOTIFY, DNSSEC inspection, DNS lookup, upstreams, Policies, Views, ACL, Rate Limiting, Blocklists, Cache, Metrics, Audit Log, Server Status, Configuration, confirmations and errors. **Nie ma Query Log**, bo taki endpoint nie istnieje. Ograniczenia szczegółowo w [API-GAPS.md](API-GAPS.md).

## Technologia

- **Go 1.23+**: serwer HTTP, bezpośredni klient REST i backend sesji.
- **Go `html/template`** oraz **`go:embed`**: wszystkie szablony, CSS/JS i ikony w pojedynczym binarnym pliku.
- **Bootstrap 5.3.6**: dołączony lokalnie, bez zależności od CDN; autorski `app.css` definiuje wzorzec OLED.
- **Vanilla JS**: wykresy natywnym Canvas na prawdziwych próbkach, bez danych syntetycznych; formularze działają bez JavaScript.
- **Ikony SVG** w stylu Lucide, osadzone lokalnie. Nie ma zależności od hostowanego zestawu ikon.

HTMX i Chart.js były technologiami preferowanymi, nie obligatoryjnymi. Ten wariant świadomie używa formularzy HTML oraz małego lokalnego renderera Canvas, aby binarka była samowystarczalna. **Nie twierdzi, że wykorzystuje HTMX albo Chart.js.**

## Instalacja gotowego `.deb` (Debian / Ubuntu)

EasyDNS musi być osobno zainstalowany i uruchomiony. Dla Linux `amd64`:

```bash
sudo apt install ./easydns-ui_0.1.0_amd64.deb
sudo systemctl status easydns-ui
sudo cat /etc/easydns-ui/panel.password
```

Dla ARM64 analogicznie: `easydns-ui_0.1.0_arm64.deb`.

Następnie otwórz na serwerze `http://127.0.0.1:8088` (lub tunel SSH dla pracy z innego komputera):

```bash
ssh -L 8088:127.0.0.1:8088 user@dns-server
```

Zaloguj się użytkownikiem `admin` i hasłem z `/etc/easydns-ui/panel.password`. Hasło **jest automatycznie generowane podczas pierwszej instalacji** i nie jest zapisywane w logach. Po ręcznej zmianie pliku hasła zrestartuj usługę.

**Token EasyDNS jest inny niż hasło panelu.** EasyDNS tworzy token sam w `/etc/easydns/data/control.token`, kiedy jego TCP REST API jest włączone. Backend Go odczytuje ten plik na każde chronione żądanie, wysyłając `Authorization: Bearer ...` **wyłącznie do EasyDNS**. Nie tworzy, nie zastępuje ani nie wyświetla tokenu. Instalator `.deb` dodaje użytkownika serwisu `easydns-ui` do grupy `easydns` (jeżeli istnieje). Jeżeli uprawnienia katalogów nadal blokują odczyt, ustaw właściwe prawa zgodnie z instalacją EasyDNS, nie kopiuj tokenu do kodu lub HTML.

Konfiguracja panelu: `/etc/default/easydns-ui`.

```ini
EASYDNS_UI_LISTEN=127.0.0.1:8088
EASYDNS_API_URL=http://127.0.0.1:9953
EASYDNS_API_TOKEN_FILE=/etc/easydns/data/control.token
```

Alternatywa bez tokenu dla API działającego tylko przez Unix socket:

```ini
EASYDNS_API_SOCKET=/etc/easydns/data/control.sock
```

Restart panelu po zmianie konfiguracji:

```bash
sudo systemctl restart easydns-ui
sudo journalctl -u easydns-ui -f
```

### HTTPS i dostęp z sieci

Domyślnie panel nasłuchuje **tylko na 127.0.0.1**. Nie publikuj portu HTTP bez TLS. Użyj tunelu SSH lub reverse proxy z HTTPS i wtedy w `/etc/default/easydns-ui` ustaw `EASYDNS_UI_COOKIE_SECURE=true`. Autoryzacja administratora w panelu: sesja podpisana HMAC, ciasteczko `HttpOnly` i `SameSite=Strict`, token CSRF dla wszystkich operacji POST, ograniczenie prób logowania, CSP i `no-store` dla stron z danymi. API EasyDNS nie jest udostępnione przeglądarce.

## Budowanie z repozytorium

```bash
# Go 1.23+ i dpkg-deb na maszynie budującej
make test
make vet
make build
./bin/easydns-ui -version
make deb GOARCH=amd64
make deb GOARCH=arm64
```

Wyniki `.deb` w `dist/`. Wszystkie zasoby panelu są embedowane.

### Budowanie pakietów `.deb` przez Docker (zalecane)

Na komputerze budującym wystarczy **Docker Engine / Docker Desktop**. Nie musisz instalować Go, kompilatora ARM, QEMU ani `dpkg-deb` na hoście. Skrypt uruchamia obraz `golang:1.23-bookworm`, wykorzystuje istniejące `scripts/build-deb.sh` do pakowania i zapisuje pliki na hoście w `dist/`. Nie uruchamia ani nie pakuje serwera Rust EasyDNS.

```bash
# Z katalogu głównego repozytorium — domyślnie dwie architektury
./scripts/build_deb.sh

# Tylko AMD64 lub ARM64
./scripts/build_deb.sh --arch amd64
./scripts/build_deb.sh --arch arm64

# Wersja pakietu i opcjonalnie inny obraz Go (musi zawierać dpkg-deb)
./scripts/build_deb.sh --version 0.2.0
IMAGE=golang:1.23-bookworm ./scripts/build_deb.sh --arch all

# Równoważne wywołanie przez Makefile
make docker-deb ARCH=all VERSION=0.1.0
```

Pliki wynikowe: `dist/easydns-ui_0.1.0_amd64.deb` i `dist/easydns-ui_0.1.0_arm64.deb`. Docker pobiera obraz przy pierwszym wywołaniu, więc wtedy potrzebny jest dostęp do rejestru obrazów. **Sam kontener budujący nie ma dostępu do sieci** (`--network none`) i kompiluje z `GOPROXY=off`. Architektury są kompilowane krzyżowo (`CGO_ENABLED=0`) z jednego obrazu; nie potrzeba `buildx`. Pliki w `dist/` należą do użytkownika uruchamiającego skrypt.

Bez Dockera nadal działa `make deb GOARCH=amd64` / `GOARCH=arm64`, ale wymaga Go i `dpkg-deb` na hoście.

Lokalne uruchomienie z już istniejącymi plikami logowania i tokenem:

```bash
EASYDNS_UI_PASSWORD_FILE=/bezpieczna/sciezka/panel.password \
EASYDNS_UI_SESSION_KEY_FILE=/bezpieczna/sciezka/session.key \
EASYDNS_API_TOKEN_FILE=/etc/easydns/data/control.token \
EASYDNS_API_URL=http://127.0.0.1:9953 \
EASYDNS_UI_LISTEN=127.0.0.1:8088 \
./bin/easydns-ui
```

Plik `panel.password` powinien zawierać tajne hasło długości co najmniej 16 znaków, a `session.key` co najmniej 32 losowe bajty lub 64 znaki hex. Gotowy pakiet tworzy oba automatycznie. W kodzie **nie ma** żadnego API tokenu ani domyślnego hasła.

## Struktura repo

```text
EasyDNS-Web/
├── cmd/easydns-ui/main.go           # Punkt wejścia Go
├── internal/config/                 # Zmienne środowiskowe
├── internal/easydns/                # Typowany REST API client; token tylko backend
├── internal/server/                 # Routing, HTML templates, sesje, walidacja
│   └── web/
│       ├── templates/              # Go HTML Templates
│       └── static/                 # OLED CSS, JS, SVG, Bootstrap 5, go:embed
├── internal/telemetry/              # Polling rzeczywistych liczników /stats
├── packaging/                       # systemd, Debian maintainer scripts, env
├── scripts/build_deb.sh             # Docker: obie architektury (bez Go/dpkg na hoście)
├── scripts/build-deb.sh             # Natomiast pakowanie .deb (Go + dpkg-deb)
├── design/
│   ├── reference/                   # 5 zaakceptowanych obrazów referencyjnych
│   └── screenshots/                 # 28 zrzutów UI z danych DEMO
├── API-MAPPING.md
├── API-GAPS.md
├── UI-STRUCTURE.md
├── DESIGN-SYSTEM.md
├── SECURITY.md
└── Makefile
```

## API i zgodność z backendem

Bazą do mapowania był dostarczony **EasyDNS v0.1.4** (załączony kod Rust `crates/dns-api/src/handlers.rs`, trasy w `lib.rs`, `docs/api.md`). Aktualnego zdalnego `master` nie potwierdzono na potrzeby tego wydania. Wdrożenie w nowszej wersji wymaga uruchomienia testów zgodności. Panel **nie definiuje nowych endpointów EasyDNS**. HTTP `/ui/telemetry` to **wewnętrzny endpoint Go**, udostępniający przeglądarce wyłącznie próbki statystyk panelu — nie jest endpointem serwera DNS.

- [API-MAPPING.md](API-MAPPING.md): szczegółowe mapowanie ekranów do oryginalnych endpointów i pól JSON.
- [UI-STRUCTURE.md](UI-STRUCTURE.md): menu, przepływy i zachowania formularzy.
- [API-GAPS.md](API-GAPS.md): nieobsługiwane funkcje i różnice wobec koncepcyjnych grafik.
- [DESIGN-SYSTEM.md](DESIGN-SYSTEM.md): paleta OLED, komponenty, typografia, wykresy.
- [SECURITY.md](SECURITY.md): model uwierzytelniania, token, TLS, uprawnienia.

### Ograniczenia danych telemetrycznych

`GET /api/v1/stats` zwraca liczniki bieżące i kwantyle opóźnień, **nie** pełną historię 24h. Go zbiera pomiary co 15 sekund i utrzymuje ostatnie 1440 próbek (**do 6 godzin**, w RAM). Na wykresach **nie pojawiają się sztuczne wartości**, a historia znika po restarcie panelu. Polityki / Views / ACL / Rate Limiting i DNSSEC mają ograniczoną możliwość edycji, zgodnie z `API-GAPS.md`.

## Licencje

Kod panelu: MIT (patrz `LICENSE`). Bootstrap CSS: MIT, informacje w `THIRD-PARTY-NOTICES.md`. RustProxy był **inspiracją stylistyczną**, nie jest komponentem tego projektu i nie jest dołączony do repozytorium.

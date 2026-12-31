# API GAP

**Status: zamknięte dla zdefiniowanego zakresu CRUD zasobów zarządzanych przez API.** Ten dokument zastępuje wcześniejszą listę brakujących endpointów. Nie oznacza wdrożenia klastra, systemu operacyjnego ani usług niezaimplementowanych w silniku DNS.

## Pokrycie API i panelu

| Obszar | EasyDNS (API bazowe 0.1.7, logowanie 0.1.9) | EasyDNS Web (bazowo 0.1.4, logowanie 0.1.6) |
| --- | --- | --- |
| Strefy Primary i Secondary | POST /zones; GET /zones/{zone} | Utwórz Primary, import, Secondary; synchronizuj Secondary |
| Konfiguracja strefy API-owned | PUT /zones/{zone}/settings | ACL transferu, NOTIFY, primaries, allow_notify, views, TSIG; ustawienia AXFR/IXFR dla Secondary, dziennik IXFR i uwierzytelnione DDNS dla Primary, ochronny settings ETag/If-Match |
| Plik strefy i rekord | GET /zones/{zone}/file; GET /records/{id} | Eksport aktualnego snapshotu, podgląd/edycja rekordu bez skanowania stronicowanej listy |
| Upstream | PUT/DELETE /upstreams/{id}; GET ze stanem własności | Dodaj, edytuj, usuń API-owned upstream |
| ACL | PUT/DELETE /policies/acls/{name} | Dodaj, edytuj, usuń API-owned ACL |
| Widoki split horizon | PUT/DELETE /policies/views/{name} | Dodaj, edytuj, usuń API-owned widok |
| DNS rate limit | PUT/DELETE /policies/rate-limit | Edytuj pełną konfigurację, przywróć ustawienia z pliku |
| Blocklist rule | GET /blocklists/rules; PUT/DELETE /rules/{id} | Lista i edycja/usuwanie API-owned reguł |
| Diagnostyka zgodności | GET /openapi.json; GET /config/check | Wybierany serwer, macierz metod REST i walidacja konfiguracji bez przeładowania |
| Query logging | GET /logging, GET/PUT /logging/{resolver-query\|zone-query}, GET /status, POST /enable\|disable\|reopen | Niezależne formularze obu strumieni, status `enabled`/`active`, filtrowanie i ograniczona historia z kursorem; odczyt logów wymaga administratora |

## Kontrola zmian i integralności

- **Osobny ETag ustawień**: `GET /zones/{zone}` zwraca `settings_etag`, a panel wysyła go w nagłówku `If-Match` dla `PUT /zones/{zone}/settings`. Przy zmianie konfiguracji strefy przez innego administratora serwer zwraca `412`, zamiast nadpisywać ustawienia. Klienci REST bez `If-Match` nadal działają ze względu na zgodność wsteczną.
- **Poprawne TSIG kierunkowe**: `transfer.tsig_key` oznacza podpisywanie transferów *wychodzących* z Secondary; `transfer_tsig_key` autoryzuje transfery *przychodzące* na Primary. Panel nie miesza tych pól.
- **Bezpieczny odczyt overlay**: brak pliku `api-overlay.yaml` oznacza pusty overlay, ale błąd uprawnień, dysku lub kodowania zwraca błąd i **nie** zamienia istniejącej konfiguracji w pustą.
- **Walidacja przed przeładowaniem**: `GET /config/check` sprawdza aktualny plik konfiguracji, overlay oraz reguły walidacji, lecz nie testuje uruchomienia listenerów, sieci, transferów ani działania na żywo. Status zgodności w panelu dotyczy metod ogłaszanych przez OpenAPI, nie praktycznego wykonania operacji ani uprawnień tokena.

## Granice systemu, a nie brakujące endpointy

- **Własność konfiguracji:** API modyfikuje `api-overlay.yaml`; nie nadpisuje zasobów z `config.yaml` ani `include:`. Nowa strefa Primary tworzy także plik ze strefą; Secondary pobiera zawartość przez AXFR/IXFR. Strefy z plików źródłowych są tylko do odczytu w edytorze konfiguracji.
- **Źródło danych:** eksport zawiera bieżące rekordy ze znormalizowanej strefy, nie oryginalny plik z komentarzami i `$INCLUDE`.
- **Bezpieczeństwo:** sekret klucza TSIG jest pokazywany raz, w odpowiedzi na jego utworzenie lub wymianę (EasyDNS 0.1.15), i nie jest zapisywany w panelu; tokenów zdalnych ani certyfikatów TLS nie wystawiamy w przeglądarce ani jako edytowalne pola.
- **Infrastruktura:** API nie realizuje tworzenia natywnego klastra DNS, wyboru lidera, kworum, orkiestracji stref na zdalnych instalacjach, zmiany listenerów/restartu procesu, długoterminowej bazy historii zapytań DNS, per-zone QPS czy ETA transferu. EasyDNS 0.1.9 udostępnia natomiast ograniczony odczyt bieżących plików `resolver-query` i `zone-query` (admin only) oraz ich niezależną konfigurację. Wiele tych funkcji wymaga odrębnych podsystemów, a nie samego REST endpointu.
- **Multi-server:** panel wybiera docelową instancję API; nie zapewnia natywnej replikacji ani automatycznego konfigurowania wszystkich węzłów. Każda instancja może natomiast tworzyć własne strefy Secondary przez REST.

## Poprawki trwałości 0.1.7 / 0.1.4

- CRUD rekordów atomowo weryfikuje ETag pod blokadą zapisu, a formularz zachowuje zmiany przy 412.
- DNSSEC i AXFR/IXFR wymagają skutecznego zapisu na dysk przed raportowaniem sukcesu.
- Reload zwraca `zone_errors` i `restart_required`; panel wyświetla oba ostrzeżenia.
- API odrzuca modyfikację ACL/views należących do pliku nawet przy kolizji z overlay (`409`), a lista polityk pokazuje wpisy zasłonięte przez konfigurację plikową.

## Weryfikacja

- Testy Go (`go test ./...`) obejmują tworzenie Secondary, eksport, zarządzanie zasobami, własność konfiguracji, potwierdzenia usuwania, CSRF, edycję parametrów transferu, kierunkowy TSIG, uwierzytelnione DDNS, konflikty ETag i odczyt diagnostyki.
- Dodano scenariusze integracyjne Rust (ETag stref, preflight) i test odczytu overlay przy błędzie I/O; ich wykonanie wymaga toolchainu Cargo/Rust 1.88+ i działającego środowiska DNS.
- Przed produkcją: `cargo test --workspace --locked`, `go test ./...`, testy AXFR/IXFR, DNSSEC, przeładowania i cofnięcia błędnej konfiguracji na docelowych serwerach.

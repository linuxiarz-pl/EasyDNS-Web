# UI-STRUCTURE — nawigacja i przepływy

## Menu (spójne na każdej stronie)

```text
EasyDNS
DNS
  Overview                 /
  Zones                    /zones
    Create primary zone    /zones/new
    Import zone file       /zones/import
    Zone details           /zones/{zone}
      Records              /zones/{zone}/records
        Add                /zones/{zone}/records/new
        Edit               /zones/{zone}/records/{id}/edit
        Delete             /zones/{zone}/records/{id}/delete
      Transfers / History  /zones/{zone}/transfers
      DNSSEC               /zones/{zone}/dnssec (read only)
      Operations           /zones/{zone}/operations
        Replace zone file  /zones/{zone}/replace
        Delete zone        /zones/{zone}/delete
  DNS lookup               /query?name=&type=
RESOLUTION & POLICY
  Upstreams                /upstreams
    Add upstream           /upstreams/new
  Policies                 /policies
  Views                    /views (read only)
  ACL                      /acl (read only)
  Rate limiting            /rate-limiting (read only)
  Blocklists               /blocklists
    Add block rule         /blocklists/new
MONITORING & SYSTEM
  Cache                    /cache
  Metrics                  /metrics
  Audit log                /audit
  Server status            /status
  Configuration            /configuration
```

Menu nie ma Query Log, restartu usługi ani mechanizmów, których EasyDNS API nie obsługuje. Aktywna sekcja podkreślona zielonym paskiem zgodnym z referencją OLED. W podstronach strefy zamiast nowych pozycji sidebar stosowane są zakładki. Wąskie ekrany mają wysuwany sidebar.

## Formularze i operacje

- Logowanie: lokalne hasło panelu i sesja HMAC. Bearer EasyDNS pozostaje w Go. Każdy mutujący formularz ma `POST` i CSRF. Panel przekłada formularz na dokładnie znaną metodę REST EasyDNS.
- Create Zone: wymagane `name` oraz `ns[]` lub pełny `zone_file`, opcjonalnie `hostmaster`, `transfer_acl`, `notify`; niezależne zakładki „From nameservers” i „From zone file”. API tworzy tylko primary.
- Add Record: wymagane `name`, `type`, `ttl`, `data`. `SOA` niedostępne. Go pobiera aktualny `ETag`, wysyła `If-Match`, wykrywa HTTP 412. 
- Edit Record: brak osobnego API GET record; Go wyszukuje rekord po identyfikatorze w liście i wypełnia formularz. Dane wpisane użytkownika przechodzą walidację form i serwera EasyDNS.
- Delete Record: osobny ekran z dokładną nazwą i typem, potwierdzenie `DELETE`, `If-Match`. Przy konflikcie nie ma wymuszonego zapisu; użytkownik wraca do listy.
- Replace Zone: użytkownik wprowadza cały nowy zone file; oryginał **nie** jest pobierany, potwierdzenie `REPLACE` i `If-Match`. Gdy treść nie przejdzie walidacji Rust, wyświetlany jest komunikat 422.
- Delete Zone: wpisanie dokładnej nazwy. API może odmówić 409 dla stref spoza overlay; panel nie udaje, że można je skasować.
- NOTIFY / Sync: widoczne w kontekście strefy, zgodnie z rolą i `notify[]`. Stan wyniku i ewentualne błędy pochodzą z API.
- DNS lookup: formularz GET; `rcode`, `aa`, `answers[]`, `authority[]`, `elapsed_ms` z jednorazowej odpowiedzi. Brak „history log”.
- Upstream Add: wymagane `address`, backend autoryzuje `POST /upstreams`. Brak opcji edit/delete.
- Policies Save: tylko `allowlist` i `block_action`; komunikaty walidacji i odrzucenia z API. Views/ACL/Rate Limiting nie mają formularzy edycji.
- Block rule: pojedynczy `rule`, walidacja pustej linii, błędy 400/422.
- Cache: flush domeny po wpisaniu `domain`, albo flush całej pamięci po wpisaniu `FLUSH ALL`.
- Configuration: `POST /config/reload` po wpisaniu `RELOAD`. Brak edytora pełnego pliku.

## Metryki i odświeżanie

Go wykonuje 1 żądanie GET `/stats` co 15 sekund niezależnie od liczby podłączonych operatorów. Przechowuje maksymalnie 1440 próbek (do 6 godzin) w RAM. Frontend odczytuje `GET /ui/telemetry` panelu, wymagające sesji. Wykresy zaczynają się dopiero po drugiej poprawnej próbce; spadki liczników po restarcie EasyDNS nie powodują fałszywych ujemnych wartości.

Serwer nie udostępnia per-zone QPS, transfer progress ani pełnych historycznych wykresów. W design references dane te są koncepcyjne. Produkcyjny UI nie podaje ich jako rzeczywistych.

## Błędy / bezpieczeństwo / responsywność

Formularze pokazują zwrócone przez EasyDNS `error.message`, bez wypisywania bearer tokenu. Konflikt 412 ma dedykowaną stronę. Potwierdzenia destrukcyjnych operacji wymagają jawnego wpisania właściwej frazy. Domyślnie dostępny jest tylko loopback; publikacja wymaga TLS reverse proxy lub tunelu SSH. Breakpointy UI: `1570`, `1130`, `820`, `540` px. CSS bez gradientów i animacji; przewidziano `prefers-reduced-motion`.

## Różnica design-reference a działające widoki

Pięć referencyjnych makiet PNG (Overview, Zones, Zone Details, Records, Metrics) to akceptacja kierunku **estetycznego**, nie specyfikacja istniejących endpointów. Implementacja zachowuje wygląd OLED, paletę, strukturę nawigacji, gęste tabele, sposób rysowania wykresów i typologię przycisków; usuwa dane, których EasyDNS nie ma. `design/screenshots/*-demo.png` przedstawiają dokładnie wyrenderowane HTML z fixture, oznaczone jako DEMO.

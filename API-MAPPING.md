# API-MAPPING — ekran → EasyDNS REST

Źródło prawdy: dostarczone EasyDNS **v0.1.4**: `docs/api.md`, `crates/dns-api/src/handlers.rs`, `crates/dns-api/src/lib.rs`. Poniższe ścieżki **po prawej stronie** należą wyłącznie do EasyDNS, prefiks REST `/api/v1` (z wyjątkiem `/readyz`). Panel pod spodem ma własne strony `/zones`, `/metrics` itd., które nie są nowymi endpointami backendu DNS.

| Widok panelu | EasyDNS REST endpoint | Metoda | Odczytywane/wysyłane pola JSON | Działania i ograniczenia |
|---|---|---|---|---|
| Overview | `/status`, `/stats`, `/health`, `/audit?n=6` | GET | `version,mode,uptime_seconds,roles.{primary,secondary,recursive,forwarder},queries_total,responses,cache_hit_rate,blocked,rate_limited,latency_p95_s,status,expired_zones,items` | Odczyt, bez fikcyjnego stanu klastra / 24h serwera |
| Zones | `/zones?page=&per_page=&name=&kind=` | GET | `items[]:{name,kind,serial,loaded,expired,records,status},pagination:{page,per_page,total}` | Filtracja i stronicowanie, bez fikcyjnego sortowania po stronie serwera |
| Create Zone | `/zones` | POST | `{name,ns[],hostmaster?,transfer_acl[],notify[]}` | Tworzenie tylko stref primary; HTTP 400/409/422 |
| Import Zone File | `/zones` | POST | `{name,zone_file,transfer_acl[],notify[]}` | Wysyłka treści całego pliku strefy (jako JSON); brak odczytu istniejących zone files |
| Zone Details | `/zones/{zone}` | GET | `name,kind,serial,loaded,expired,records,status,config,journal_entries,dnssec`, `ETag` | Szczegóły strefy, konfiguracja i stan; `config` tylko odczyt |
| Records | `/zones/{zone}/records?name=&type=&page=&per_page=` | GET | `items[]:{id,name,type,ttl,data},pagination,serial`, `ETag` | Tabela, filtry, odczyt tylko primary/secondary; brak endpointu `GET /records/{id}` |
| Add Record | `/zones/{zone}/records` | POST | `{name,type,ttl,data}`, nagłówek `If-Match: "serial"` | Tylko primary, SOA wykluczone; 412 przy konflikcie seriala |
| Edit Record | `/zones/{zone}/records/{id}` | PUT | `{name,type,ttl,data}`, `If-Match` | Aktualizacja całego rekordu; ID wcześniej z listy; 400/404/409/412/422 |
| Delete Record | `/zones/{zone}/records/{id}` | DELETE | `If-Match`; identyfikator rekordu w URL | Potwierdzenie DELETE, bez usuwania SOA |
| Replace Zone | `/zones/{zone}` | PUT | `{zone_file}`, `If-Match` | Pełna podmiana, ETag 412, 422 dla błędu treści, brak GET tekstu pliku |
| Delete Zone | `/zones/{zone}` | DELETE | identyfikator strefy z URL | Tylko strefy API-overlay; 409 dla plikowych; potwierdzenie nazwy |
| Transfer History | `/zones/{zone}/transfers` | GET | `items[]:{time_unix,direction,kind,peer,serial,records,ok,error,duration_ms}` | Historia, **nie** żywa kolejka lub procentowy progres |
| Secondary Sync | `/zones/{zone}/sync` | POST | zwrot `result,serial` | Wyłącznie secondary; 409 jeśli inny typ; 502 przy błędzie transferu |
| DNS Notify | `/zones/{zone}/notify` | POST | zwrot `targets` | Tylko gdy skonfigurowano cele; HTTP 202 oznacza akceptację wysyłki |
| DNSSEC Status | `/zones/{zone}` | GET | `dnssec` / `config.dnssec` | Stan i parametry tylko do odczytu; brak REST API do generowania/rotacji kluczy |
| DNS Lookup | `/query?name=&type=` | GET | `rcode,aa,answers[],authority[],elapsed_ms` | Jedno bieżące zapytanie; API nie daje historii zapytań klientów |
| Upstreams | `/upstreams` | GET | `items[]:{group,strategy,servers[]:{address,stats:{queries,failures,healthy,ewma_rtt_ms,...}}}` | Bieżące grupy i zdrowie serwerów, bez edit/delete upstream |
| Add Upstream | `/upstreams` | POST | `{address}` | Dodaje do overlay i przeładowuje konfigurację |
| Policies | `/policies` | GET | `policy,rate_limit,views,acls,api_allowed_clients,recursion_allowed_clients` | Odczyt aktywnych ustawień |
| Policies Settings | `/policies` | PUT | `{allowlist:[],block_action}` | Tylko te dwa pola zapisywalne; pozostałe nie mają REST CRUD |
| Views | `/policies` | GET | `views[]` | **Read-only**; brak create/edit/delete views |
| ACL | `/policies` | GET | `acls,recursion_allowed_clients,api_allowed_clients` | **Read-only**; brak edycji nazwanych ACL i client ACL |
| Rate Limiting | `/policies`, `/stats` | GET | `rate_limit,rate_limited` | **Read-only**; licznik zbiorczy, brak zmian limitera |
| Blocklists | `/blocklists` | GET | `lists[],loaded[],rules,update_interval,state` | Odczyt list, stan i liczba reguł; brak listy pojedynczych reguł z GET |
| Add Block Rule | `/blocklists` | POST | `{rule}` | Dodaje pojedynczą regułę; brak edit/delete per-rule |
| Cache | `/cache` | GET | `entries,capacity,hits,misses,inserts,evictions,expired,stale_served,prefetches` | Liczniki, bez listowania kluczy cache |
| Flush Cache | `/cache` / `/cache?domain=...` | DELETE | zwrot `removed` | Usuwa całość (potwierdzenie) albo wskazaną domenę |
| Metrics | `/stats` | GET | `queries_total,responses,sources,latency_p50_s,latency_p95_s,latency_p99_s,cache,blocked,rate_limited,uptime_seconds` | Statystyki bieżące; szereg czasowy wyliczany z odczytów w pamięci Go |
| Audit Log | `/audit?n=` | GET | `items[]:{time_unix,actor,action,target,result,detail}` | Ostatnie zdarzenia administracyjne; brak filtrowania czasu / Query Log |
| Server Status | `/status`, `/health`, `/readyz` | GET | `listeners,roles,zones,version,mode,uptime_seconds,expired_zones`, plaintext `/readyz` | Odczyt, brak akcji start/stop usługi |
| Configuration | `/status`, `/policies` | GET | `mode,version,roles.default_resolution,dnssec_validation,policy.block_action,...` | Odczyt wybranych parametrów, brak ogólnego edytora konfiguracji |
| Hot Reload | `/config/reload` | POST | raport / stan reload (serwerowy response) | Odświeża konfigurację z dysku, poprzednia pozostaje aktywna gdy błąd |

## Autoryzacja i odpowiedzi

- TCP: EasyDNS generuje sam `control.token` w `<data_dir>/control.token` przy włączonym API TCP. Go odczytuje token z pliku w backendzie i używa `Authorization: Bearer TOKEN` do EasyDNS. Token nie jest udostępniany w HTML ani JavaScript.
- Unix: `control.sock`, prawo dostępu wg właściciela/grupy, bez bearer tokenu; serwer audytuje UID/PID.
- Typowy błąd: `{"error":{"status":412,"message":"..."}}`; panel wyświetla serwerowy `message` i odpowiednie ostrzeżenie.
- Obsługiwane statusy: m.in. 400 nieprawidłowe parametry, 401/403 brak uprawnień, 404 brak zasobu, 409 konflikt, **412** niezgodność `If-Match`, **422** odrzucony zone file/RDATA, 502 problem secondary, 503 niedostępny stan, 500 błąd wewnętrzny.
- `ETag` (nazwa serial) pobierany z listy rekordów / szczegółów strefy i zachowywany przez Go w formularzu; przy zapisie wysyłany `If-Match`.
- Endpoint `GET /api/v1/openapi.json` istnieje, ale panel go nie wywołuje do generowania fikcyjnych formularzy.
- Lokalna trasa Go `GET /ui/telemetry` **nie jest endpointem EasyDNS**: zwraca tylko zmierzone sample JSON i wymaga zalogowania do panelu.

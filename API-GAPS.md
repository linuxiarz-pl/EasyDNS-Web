# API-GAPS — brakujące funkcje, których UI nie udaje

Sprawdzono rzeczywisty kod EasyDNS Rust 0.1.4, nie roadmapę. Oryginalne referencyjne obrazy z projektu UI zawierały niektóre hipotetyczne metryki i oznaczenia — działający panel **nie pokazuje ich jako danych z serwera**.

| Brak / ograniczenie | Rzeczywisty stan API i zachowanie panelu |
|---|---|
| Query Log | Brak REST endpointu do listy historii zapytań DNS. Lookup to tylko jednorazowe `GET /query`. Nie ma strony Query Log. |
| Klaster, node health, 3/3 nodes | `GET /status` nie zwraca członków klastra. Panel pokazuje stan **pojedynczego** EasyDNS, bez wymyślania „Connected to cluster”. |
| 24-godzinne historyczne dane i wybór dowolnej daty | `/stats` zwraca migawkę/liczniki. Go zbiera tylko realne próbki co 15 s (do 6 godzin w pamięci), bez fikcyjnego 24h. Po restarcie historia znika. |
| Wykres QPS przypisany do konkretnej strefy | API nie zwraca per-zone QPS. Nie ma takiego wykresu w działającym Zone Details. |
| Transfer queue z `progress 64%`, ETA, pending list | `/zones/{zone}/transfers` zwraca **historię** AXFR/IXFR; nie udostępnia kolejki/progresu procentowego. Panel pokazuje tabelę realnej historii. |
| Dowolna edycja ZoneConfig | REST umożliwia utworzenie primary, podmianę tekstu strefy oraz usunięcie overlay-zone, ale nie pozwala zmieniać transfer ACL / NOTIFY / TSIG na istniejącej strefie. Konfiguracja read-only. |
| Tworzenie secondary przez REST | `/zones` POST tworzy tylko primary. Secondary może zostać zsynchronizowana, jeśli już istnieje w konfiguracji. |
| Pobranie źródłowego zone-file do edytora | Brak `GET zone_file`. Formularz replace wymaga samodzielnego podania **całego** pliku. |
| Indywidualny endpoint GET record | Brak `GET /zones/{zone}/records/{id}`. Panel szuka ID na paginowanej liście (limit 100 stron po 1000 rekordów). |
| SOA edytowany jako zwykły rekord | EasyDNS odrzuca SOA w CRUD rekordów. Panel zarządza SOA tylko przez pełną podmianę zone-file. |
| Pełny CRUD Views | `/policies` GET wystawia widoki, lecz brak REST zapisu tych struktur. Widok read-only. |
| Pełny CRUD ACL | Nazwane ACL i API/recursion client ACL wystawione do odczytu, brak odpowiednich PUT/POST/DELETE. Widok read-only. |
| Edycja Rate Limiting | `/policies` GET i `/stats.rate_limited` są dostępne, ale brak REST aktualizacji limitów. Widok read-only. |
| Pełna edycja polityk | `/policies` PUT obsługuje wyłącznie `allowlist` i `block_action`. Pozostałe ustawienia tylko do odczytu. |
| DNSSEC lifecycle, nowe klucze, signing | Status może być widoczny w GET zone, nie ma REST zarządzania kluczami. Tylko odczyt. |
| Lista konkretnych reguł Blocklist | GET `/blocklists` zwraca źródła i sumę reguł, nie każdy element. POST dodaje regułę; brak CRUD reguł. |
| Edit/Delete Upstream | `GET /upstreams`, `POST /upstreams` są faktyczne; brak aktualizacji/usunięcia. |
| Key browser / delete pojedynczego cache entry | `/cache` daje liczniki i flush całości lub domeny, nie listę kluczy cache. |
| Restart/stop server, zmiana portów z UI | REST udostępnia hot-reload konfiguracji, nie start/stop serwera ani pełny edytor `config.yaml`. |
| Rotacja tokenów API | Lokalny auto-token jest generowany przez EasyDNS i weryfikowany w jego kodzie; brak REST endpointu do rotacji. UI nie pozwala go edytować ani wyświetlić. |
| CPU, RAM, disk / host load przez `/stats` | Odpowiedź EasyDNS `stats` nie zawiera pełnych metryk OS. UI nie rysuje CPU/RAM/disk na podstawie fikcyjnych danych. |
| Serwerowy eksport CSV/report z /stats | Brak odpowiedniego export endpointu w REST. Panel umożliwia przeglądanie liczników, bez fikcyjnego raportu. |

Priorytet: zgodność API przed dekoracyjną zgodnością z koncepcyjnym obrazem. Gdy wyświetlanie danych jest niemożliwe, panel pokazuje tekst informacyjny lub brak widoku; nie generuje fałszywych wartości.

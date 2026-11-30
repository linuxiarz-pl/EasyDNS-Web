# EasyDNS — OLED design system

Punktem odniesienia są dołączone do zadania przykłady z RustProxy 0.43.1 (stylistyka, nie kod ani funkcjonalność) oraz zatwierdzone makiety w `design/reference/`.

## Kolory (rzeczywiste zmienne CSS)

| Token | HEX | Użycie |
|---|---|---|
| `--bg` | `#050807` | Tło OLED |
| `--sidebar` | `#060908` | Lewa nawigacja |
| `--panel` | `#111614` | Tabele i panele |
| `--panel-alt` | `#151b17` | Powierzchnie drugiego planu |
| `--field` | `#0b100e` | Wypełnienie pól formularza |
| `--line` | `#323b37` | Cienkie obramowania |
| `--text` | `#eff3ed` | Główny tekst |
| `--muted` | `#a5b1aa` | Drugi poziom typografii |
| `--subtle` | `#7f9087` | Etykiety pomocnicze |
| `--green` | `#a6d79d` | OK, akcje podstawowe, aktywna karta |
| `--cyan` | `#6fcde0` | Pierwsza seria wykresu, focus |
| `--amber` | `#f2b42f` | Ostrzeżenie, druga seria wykresu |
| `--red` | `#e88a8a` | Błędy, operacje niebezpieczne |

Brak gradientów, glassmorphism, miękkich cieni i ozdobnego monogramu. Proste narożniki 2–3 px, obramowania 1 px, małe przyciski konturowe. Podstawowe akcje w kolorze zielonym, destrukcyjne czerwone i opisane tekstem; ikona nigdy nie jest jedynym oznaczeniem przycisku, jeśli wymaga jasnego potwierdzenia.

## Typografia / grid

`Inter` (jeśli dostępny w systemie), potem systemowy sans-serif. Dane liczbowe, DNS i etykiety tabel: systemowy monospace. Sidebar desktop 208 px, topbar 48 px; karta minimum ok. 185 px, gap 9–13 px, table row 38 px, typografia body 13 px. Układ wykresów 3 kolumny desktop, 2 tablet i 1 mobile. Wszystko w rozdzielczości desktop 1920×1080 z rzeczywistym przepływem dokumentu, bez sztucznego przycinania.

## Wykresy

Lekka, cienka linia 1.65 px, subtelna siatka przerywana, cyjan i bursztyn dla serii, minimalne legendy, oś X z czasami próbek. Żadne wartości statystyczne nie są animowane ani sztucznie uzupełniane. Unikamy mieszania licznika narastającego z QPS. Brak danych? Komunikat „Collecting live samples”.

## Przyciski / formularze

`btn-ui` (kontur), `btn-primary-ui` (zielony), `btn-danger-ui` (czerwony), `btn-small` (tabela). Pola mają wyraźny focus i tekstowy label, z gwiazdką dla wymaganych parametrów. `ETag` do konkurowania o serial, ostrzeżenie 412, osobne potwierdzenia operacji: delete/replace/cache flush/reload.

Źródłem implementacji jest `internal/server/web/static/app.css`. Zmiany design systemu należy wprowadzać tam, a nie w obrazach PNG.

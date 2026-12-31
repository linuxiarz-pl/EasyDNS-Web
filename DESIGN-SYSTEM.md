# EasyDNS Web design system

The panel reads like the zone file it edits. Source of truth: `static/app.css` and the templates in `templates/base.gohtml` and `templates/pages/`.

## Rules

- DNS data (names, serials, TTLs, record values) is monospace. Labels and prose are sans-serif. IBM Plex if installed, otherwise system fonts.
- Yellow has one meaning: not saved yet, or needs you. Never use it for decoration.
- Structure comes from thin rules and alignment. No rounded cards, gradients or shadows.
- Status is always written out, never colour alone.
- Interface text uses commas or colons, not long dashes.

## Themes

`data-bs-theme` on `<html>` is `light` (default) or `dark`, set by the server from the `easydns_ui_theme` cookie. Use only variables for colours outside the two theme blocks.

| Variable | Light | Dark | Purpose |
|---|---|---|---|
| `--ground` | `#f7f8f8` | `#14181a` | Page |
| `--sheet` | `#ffffff` | `#1b2023` | Panels, fields, text on dark buttons |
| `--inset` | `#f0f1f0` | `#101315` | Code blocks |
| `--ink` | `#15181a` | `#e8ebec` | Text, strong rules, primary buttons |
| `--soft` | `#566065` | `#a3adb1` | Secondary text |
| `--rule` | `#dfe3e4` | `#2f373b` | Thin rules |
| `--link` | `#0b4fd1` | `#8bb8ff` | Links |
| `--mark` | `#ffe45c` | `#453b00` | Large yellow areas |
| `--flag` | `#ffe45c` | `#ffe45c` | Small yellow marks in text |
| `--late` | `#a3123a` | `#ff8fa3` | Errors, destructive actions |
| `--good` | `#0b6b50` | `#5cc79f` | Healthy |
| `--warn` | `#8a4b00` | `#eda95a` | Warning |
| `--chart-1` to `--chart-4` | `#1f5fc4` `#c2410c` `#0f8a6a` `#a8157f` | `#5b9bf5` `#e07a35` `#22a07a` `#d65db1` | Chart series |

## Charts

Four colours in fixed order. The fifth server and later reuse them with another dash. Each chart lists its series with values, because some pairs are close for colour-blind readers. One axis per chart; missing samples are gaps, never zero.

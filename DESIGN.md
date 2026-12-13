# jj-cliente Design System (`DESIGN.md`)

`jj-cliente` is a pure-Go native desktop Jujutsu (`jj`) VCS client built on MyGo 1.0 (`package ui`, `package style`).

## Surface Mode

**Operate.** Users come here to inspect commit graphs, resolve conflicts, rewrite history, review diffs, and manage bookmarks with speed and confidence. Priority order:

1. **Scanability** — commit graphs, unique change-ID prefixes, working-copy `@`, bookmarks, and conflicts read at a glance.
2. **Keyboard velocity** — first-class shortcuts, command palette (`⌘K`), focus visibility, and predictable focus order.
3. **Visual calm** — flat layered neutral chrome so syntax highlighting, graph lanes, and VCS status signals carry meaning without competing with button chrome.
4. **Precision in details** — hairline 1px borders, tabular numerals, uniform 24×24 outline iconography, and WCAG AA contrast in both Light and Dark themes.

## Reference Anchors

Visual decisions are grounded in four inspected desktop/developer UI references:

- **SpecGit** (`https://uizze.com/packs/89236c37-4ffc-4820-aaa9-bc5875263e3f`) — 40px top workbench bar (left repository identity + status pill; right grouped icon actions + single primary CTA), 32px sub-toolbar with compact right-aligned segmented mode switch, and 26px bottom status bar.
- **NetPulse** (`https://uizze.com/packs/95e5a347-fd05-4eda-8f3a-a6fe1448dc36`) — 200px left sidebar in Settings, strictly content-sized segmented controls, switches paired with 1-line helper text, and compact single-line amber read-only preview banner (`--at-op`).
- **Appwrite Cloud** (`https://uizze.com/packs/e74c503e-3e5d-42f5-8809-1105a80a6637`) — Dark neutral elevation steps and grouped list rows with leading outline icon, title/subtitle stack, right-aligned monospace keycaps, and slim shortcut hint footer.
- **Texure** (`https://uizze.com/packs/b8fb8a95-cfdd-48ad-804c-9700ff4f4a38`) — Crisp light neutral surfaces (`#ffffff`, `#f6f7f9`, `#0f141e`, `#57606b`), top-bar command trigger with embedded `⌘K` keycap, and borderless clickable project rows.
- **Lucide Icons** (ISC/MIT) — Single uniform 24×24 outline SVG icon family (`stroke="currentColor"`, `stroke-width="1.75"`, round caps and joins) in `internal/icons`.

## Tokens (`internal/theme`)

### Surfaces & Chrome

| Token | Light | Dark | Role |
|---|---|---|---|
| `CanvasBGPair` | `#ffffff` | `#141518` | Primary content canvas (graph, diff editor, settings content) |
| `ChromeBGPair` | `#f6f7f9` | `#191b1f` | Top toolbar, left sidebar, status bar, start backdrop |
| `SurfaceBGPair` | `#ffffff` | `#1e2025` | Cards, inputs, popovers, dialogs |
| `SurfaceHoverPair` | `#eef0f4` | `#262930` | Control hover fill |
| `SurfacePressedPair` | `#e4e7ee` | `#2f333c` | Control active/pressed fill |
| `InsetBGPair` | `#f1f3f6` | `#111215` | Revset input, hunk headers, inset wells |
| `BorderPair` | `#e1e5eb` | `#2b2e36` | Standard 1px hairline border |
| `BorderStrongPair` | `#c6cdd6` | `#3e4350` | Input and control outlines |

### Text & Accent

| Token | Light | Dark | Role |
|---|---|---|---|
| `TextPrimaryPair` | `#0f141e` | `#f4f5f7` | Primary text (WCAG AAA on all neutral surfaces) |
| `TextMutedPair` | `#57606b` | `#9ca3af` | Secondary text, metadata, captions (WCAG AA >= 4.5:1 on all surfaces) |
| `AccentPair` | `#2b62ef` | `#3362e6` | Primary CTA fill & light focus ring (WCAG AA >= 4.5:1 w/ white text) |
| `AccentHoverPair` | `#2251cc` | `#2b56d1` | Primary CTA hover fill |
| `AccentPressedPair` | `#1b42aa` | `#2448b5` | Primary CTA pressed fill |
| `AccentLinkPair` | `#2b62ef` | `#7aa2ff` | Accent text on surfaces, Change ID unique prefix, dark focus ring |

### Selection, Keycaps & VCS Semantics

| Token | Light | Dark | Role |
|---|---|---|---|
| `RowSelectedBGPair` | `#ebf1fe` | `#1e2942` | Selected commit row / selected file row fill |
| `RowSelectedBorderPair` | `#b8cdfa` | `#364d7a` | Subtle 1px selection outline when needed |
| `RowHoverBGPair` | `#f3f5f8` | `#23262d` | Subtle hover fill for log & recent repo rows |
| `WorkingCopyBGPair` | `#eff4ff` | `#1b253b` | Subtle `@` working-copy row wash |
| `KeycapBGPair` / `KeycapTextPair` | `#f1f3f6` / `#47505c` | `#252830` / `#cbd2dc` | Shortcut keycaps (`⌘K`, `⌘S`) |
| `ChangeIDPrefixPair` / `ChangeIDRestPair` | `#2b62ef` / `#57606b` | `#7aa2ff` / `#9ca3af` | Unique vs remaining characters of Change IDs |
| `DiffAddTextPair` / `DiffAddBGPair` | `#166534` / `#dcfce7` | `#86efac` / `#14532d` | Added file indicator `[A]` & `+N` stat |
| `DiffDelTextPair` / `DiffDelBGPair` | `#991b1b` / `#fee2e2` | `#fca5a5` / `#7f1d1d` | Deleted file indicator `[D]` & `-M` stat |
| `DiffModTextPair` / `DiffModBGPair` | `#92400e` / `#fef3c7` | `#fde68a` / `#78350f` | Modified file indicator `[M]` |

Semantic VCS badges (`LocalBM`, `RemoteBM`, `Tag`, `Workspace`, `Conflict`, `InheritedConflict`, `Immutable`, `Divergent`), banners (`Warn`, `Danger`, `Info`), and the 8-color graph lane cycle (`LaneColorPairs`) are defined in `internal/theme/theme.go` and verified automatically in `internal/theme/theme_test.go`.

### Spacing, Radius & Typography Scales

- **Spacing (4px base grid):** `Space1=4`, `Space2=8`, `Space3=12`, `Space4=16`, `Space5=20`, `Space6=24`, `Space8=32`.
- **Radius:** `RadiusSM=4` (badges/keycaps/chips), `RadiusMD=6` (buttons/inputs/segmented/list rows), `RadiusLG=8` (cards/popovers/menus), `RadiusXL=10` (dialogs/start container).
- **Type:** `TextXS=11`, `TextSM=12`, `TextBase=13`, `TextMD=14`, `TextLG=18`, `TextXL=22`.
- **Icons:** `IconXS=12`, `IconSM=14`, `IconMD=16`, `IconLG=20`.
- **Chrome budgets:** `TopToolbarHeight=40`, `SubToolbarHeight=32`, `StatusBarHeight=26`, `SettingsSidebarW=200`, `SettingsMaxContentW=680`, `StartCardMaxW=680`, `LogRowMinHeight=44`.

## Contract Rules

1. **One `ui.Theme` root per window:** Every window view wraps its tree in `theme.Root(...)` (`ui.Themed`), which adapts to system Light/Dark, `HighContrast`, and `TextScale`.
2. **At most one primary accent CTA per toolbar or panel:** Keep navigation and utility controls borderless/ghost so the primary action stands out immediately.
3. **No box-in-a-box containers:** List items (commits, recents, revset presets, changed files) use flat rows with subtle hover/selection fills or hairline dividers — never bordered buttons nested inside bordered cards.
4. **No thick colored side borders:** Selection and callouts rely on surface tints and subtle 1px hairlines, never `border-left` / `border-right` above 1px.
5. **Content-sized segmented controls:** Every `ui.Segmented` uses `theme.ContentFit` (`s.Width(s.Fit)`) and never stretches across full card width.
6. **Tabular numerals everywhere numeric:** Apply `theme.Tabular` / `theme.MonoTabular` (`s.FontFeatures("tnum")`) to line numbers, counts, hashes, op IDs, and `+N/-M` diff stats.
7. **Unified iconography:** All UI icons come from `internal/icons` via `ui.Icon`. Never use ASCII art (`::`, `[x]`) or emoji as UI icons.
8. **Native MyGo feedback & timers:** Use `c.Toast` / `c.ToastAction` / `c.AddToast` for transient feedback and `c.After` for UI timers so headless `ui.NewTester` virtual time stays deterministic.
9. **Automated contrast floor:** Every text/surface pair must pass WCAG AA (`>= 4.5:1`) and every graph lane / UI graphic accent must pass `>= 3.0:1` in both Light and Dark themes (`go test ./internal/theme`).

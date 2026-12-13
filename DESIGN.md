---
name: Headboard
description: A live status board for a Headscale tailnet, dark teal-ink shell around a neutral work area.
colors:
  accent-400: "oklch(0.8 0.13 182)"
  accent-500: "oklch(0.704 0.123 183)"
  accent-600: "oklch(0.6 0.105 185)"
  accent-700: "oklch(0.511 0.086 186)"
  on-accent: "oklch(0.129 0.042 264.695)"
  rail: "oklch(0.212 0.026 245)"
  rail-fg: "oklch(0.946 0.008 237)"
  rail-muted: "oklch(0.748 0.026 239)"
  rail-border: "oklch(0.277 0.028 243)"
  surface: "oklch(0.14 0.014 235)"
  surface-raised: "oklch(0.18 0.017 235)"
  surface-sunken: "oklch(0.23 0.019 235)"
  border: "oklch(0.3 0.024 235)"
  text: "oklch(0.95 0.012 220)"
  text-muted: "oklch(0.69 0.023 225)"
  ok: "oklch(0.8 0.12 166)"
  attention: "oklch(0.84 0.13 77)"
  danger: "oklch(0.7 0.17 27)"
  rail-light: "oklch(0.212 0.026 245)"
  rail-border-light: "oklch(0.277 0.028 243)"
  surface-light: "oklch(0.976 0.003 265)"
  surface-raised-light: "oklch(1 0 0)"
  surface-sunken-light: "oklch(0.955 0.004 255)"
  border-light: "oklch(0.915 0.006 250)"
  text-light: "oklch(0.22 0.02 255)"
  text-muted-light: "oklch(0.5 0.02 255)"
  ok-light: "oklch(0.5 0.13 166)"
  attention-light: "oklch(0.5 0.13 77)"
  danger-light: "oklch(0.54 0.18 27)"
typography:
  display:
    fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "1.375rem"
    fontWeight: 600
    lineHeight: "1.75rem"
    letterSpacing: "-0.01em"
  title:
    fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "1.0625rem"
    fontWeight: 600
    lineHeight: "1.5rem"
  body:
    fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: "1.25rem"
  eyebrow:
    fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "0.6875rem"
    fontWeight: 600
    lineHeight: "1rem"
    letterSpacing: "0.06em"
  mono:
    fontFamily: "ui-monospace, 'SF Mono', 'Cascadia Mono', Menlo, monospace"
    fontSize: "0.75rem"
    fontWeight: 400
    lineHeight: "1rem"
    fontFeature: "tnum"
rounded:
  xs: "4px"
  sm: "6px"
  md: "8px"
  lg: "12px"
  xl: "16px"
  full: "9999px"
spacing:
  "1": "4px"
  "2": "8px"
  "3": "12px"
  "4": "16px"
  "6": "24px"
  "8": "32px"
components:
  button-default:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "44px"
  button-default-hover:
    backgroundColor: "{colors.surface-sunken}"
  button-primary:
    backgroundColor: "{colors.accent-500}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "44px"
  button-primary-hover:
    backgroundColor: "{colors.accent-400}"
  button-primary-active:
    backgroundColor: "{colors.accent-600}"
  button-danger:
    backgroundColor: "transparent"
    textColor: "{colors.danger}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "44px"
  button-danger-solid:
    backgroundColor: "{colors.danger}"
    textColor: "#ffffff"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "44px"
  button-ghost:
    backgroundColor: "transparent"
    textColor: "{colors.text-muted}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
  input:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "44px"
  badge:
    backgroundColor: "{colors.surface-sunken}"
    textColor: "{colors.text-muted}"
    typography: "{typography.mono}"
    rounded: "{rounded.sm}"
    padding: "2px 6px"
  filter-chip:
    backgroundColor: "transparent"
    textColor: "{colors.text-muted}"
    rounded: "{rounded.full}"
    padding: "4px 12px"
    height: "44px"
  table-frame:
    backgroundColor: "{colors.surface-raised}"
    rounded: "{rounded.lg}"
  table-header:
    backgroundColor: "{colors.surface-sunken}"
    textColor: "{colors.text-muted}"
    typography: "{typography.eyebrow}"
    padding: "12px 16px"
  list-row:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text}"
    padding: "10px 16px"
    height: "56px"
  health-band:
    backgroundColor: "{colors.rail}"
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
    padding: "12px 16px"
  needs-list:
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
  drawer:
    backgroundColor: "{colors.surface}"
    width: "576px"
  confirm:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.lg}"
    padding: "20px"
    width: "448px"
  more-sheet:
    backgroundColor: "{colors.surface-raised}"
    rounded: "{rounded.xl}"
  rail:
    backgroundColor: "{colors.rail}"
    width: "256px"
  bottom-nav:
    backgroundColor: "{colors.rail}"
    textColor: "{colors.text-muted}"
    height: "56px"
---

# Design System: Headboard

## Overview

**2026-10-12 (card #310, superseded for the light desktop sidebar by the light-shell note below):** the shell (sidebar, phone header, bottom bar) is ink in **both** themes; the light work area is neutral grey-white; primary buttons are deep teal with white text in light and bright teal with ink text in dark. The mark is an H whose crossbar runs through a white node ringed in teal (`BrandMark`); app icons put it on an ink tile with a teal node.

**2026-10-12 (logo):** the mark is now the Pulse H: two posts joined by a heartbeat line instead of a crossbar (`BrandMark`). In the app it sits on the teal tile with ink posts and a white pulse; the favicon and PWA icons put white posts and a teal pulse on an ink tile.

**Creative North Star: "The Ops Status Board"**

Headboard is a live status board kept open all day in a dim operations corner and pulled up on a phone at night when something breaks. The screen splits into two materials: a teal-ink shell (rail, phone header, bottom bar, health band) that frames the work, and a neutral blue-grey work area where devices, policy and people are read and changed. Colour is restrained but every colour has a job: one teal accent for "you are here / do this", amber for "waiting on a person", green and red only as status.

Density is a console's density: 14 px body, fixed columns, single-line health summary at the top, then anything waiting, then the board. Nothing is decorative; frames exist only where they hold a table or list. Light is the default theme (since 2026-10-12); dark is a full sibling palette, not an inversion, kept for people who choose it. System font stacks are a deliberate choice: native inside an installed PWA and nothing to download.

The one moment of personality is the status flip: when a live update changes a device, only that label's letters rotate in, one after another. Everything else moves quickly or not at all.

**Key Characteristics:**
- Teal-ink tinted shell around a neutral work area; one teal accent.
- Status is always a dot plus a label; colour never carries meaning alone.
- Technical values (addresses, keys, DNS names) are monospace with tabular digits and copy on click.
- Two elevations: flat-with-border, and raised for anything floating.
- Touch targets at least 44 px and 16 px form text below 48rem.
- Signature motion: the letter-by-letter status flip.

## Colors

A cool, low-chroma blue-grey neutral family (hue 220-235) under a teal shell (hue 180-190), with one teal accent (hue 174) and three status hues. Every runtime colour has a dark value (frontmatter base keys) and a light value (`-light` keys); the light status hues are darkened so their 10-15 % tints and 40 % borders keep reading on white.

### Primary
- **Signal Teal** (accent-500 in dark, accent-600 in light): primary button fill, active nav item tint (15 %), active tab underline, active filter chip, focus ring (2 px outline, 2 px offset), selection highlight, brand tile. accent-400 is hover on primary and the accent text colour in dark; accent-700 is the accent text colour in light.
- **Ink on Teal** (on-accent): text and icons on a teal fill.

### Secondary
- **Waiting Amber** (attention, an alias of warn): anything waiting on a person. Used as a status dot, as a 5-10 % tint, as a 35-40 % border, and as the "N need you" text. Also the expired-key dot and warning notices.

### Tertiary
- **Live Green** (ok): online dots, the connected health dot, "copied" confirmation tint.
- **Hazard Red** (danger): failed assertions, unavailable Headscale, error notes (10 % tint, 40 % border), outlined destructive buttons, the one solid destructive button inside Confirm.

### Neutral
- **Teal Ink** (rail) and **Teal Ink Edge** (rail-border): the shell only. Desktop rail, desktop top bar (90 % with blur), phone header and bottom bar (95 % with blur), and the health band.
- **Deep Slate** (surface): page background, drawer and dialog body.
- **Raised Slate** (surface-raised): tables, list cards, inputs, default buttons, sheet footers.
- **Sunken Slate** (surface-sunken): table header, hover fill, neutral badges, skeletons.
- **Slate Line** (border): every hairline border and divider.
- **Frost** (text) and **Mist** (text-muted): primary and secondary text. An absent state (offline, not linked) reads in Mist with a 40 % Mist dot rather than red.

### Named Rules
**The Shell Is Tinted Rule.** Only the shell (rail, top bar, phone header, bottom bar, health band) uses rail colours. The work area stays neutral so the content is the quiet part of the screen.

**The One Accent Rule.** Teal is the only brand colour. Green, amber and red are status, never decoration.

**The Dot And Label Rule.** Every status is an 8 px dot beside a word. A colour on its own means nothing.

**The Absent Is Grey Rule.** Offline or not-yet-linked is grey, not red. Red is reserved for something that actually failed. One exception: an offline server on the Dashboard is red, because a server is meant to be up, so its absence is a failure, not a person who went home.

## Typography

**Display Font:** system sans (`ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif`)
**Body Font:** the same system sans
**Label/Mono Font:** system mono (`ui-monospace, 'SF Mono', 'Cascadia Mono', Menlo, monospace`), tabular figures

**Character:** native and unbranded on purpose: the console feels like part of the operating system it is installed on, and the mono face does the technical work.

### Hierarchy
- **Display** (600, 22 px / 28 px, -0.01em): page titles (one h1 per route), drawer titles, the offline heading.
- **Title** (600, 17 px / 24 px): section, sheet and dialog titles. A `Section` is a titled block, not a card.
- **Body** (400-500, 14 px / 20 px): all running text, table cells, buttons, nav items. Row titles are 500.
- **Small** (12 px): badges, "updated Ns ago", role names, copy-button values.
- **Eyebrow** (600, 11 px / 16 px, 0.06em, uppercase): table column headers only. The 11 px size without uppercase also serves the bottom-bar labels and the rail subtitle.
- **Mono** (12 px in controls, 0.9em inline, tabular): addresses, keys, tags, roles, commands.

### Named Rules
**The Mono Means Technical Rule.** If a person might copy it or compare it digit by digit (an address, key, tag, command), it is monospace with tabular figures. Prose never is.

**The No Kicker Rule.** Page headings stand alone: a 22 px title and an optional one-line muted description below it. No eyebrow or kicker sits above a heading.

## Layout

Desktop (64rem and up) is a fixed 256 px tinted rail on the left, a tinted top bar (health word, needs pill, search with a keyboard hint) and a centred work column capped at 80rem (`max-w-7xl`). Below 64rem the rail becomes a sticky tinted phone header (brand, one-word health, search) and a fixed tinted bottom bar of up to four pages plus More; the More sheet holds the rest and the theme toggle. Page gutters are 16 px on phone, 24 px from 40rem, 32 px from 64rem.

Spacing steps are 4 / 8 / 12 / 16 / 24 / 32 px. Route blocks stack 20 px apart; sections stack their title and content 12 px apart.

The Dashboard is the landing page for admins (members land on their devices); the Devices board is the reference layout: health band, then the needs list (only when something waits), then the filter row (search, filter chips, sort), then the board. At 80rem and up the board shows six fixed columns: Device · Status · Addresses · Owner · Routes · Last seen. Between 48rem and 80rem it shows four (Device · Status · Addresses · Owner); route state (exit node, subnet routes, awaiting approval) moves under the device name beside its tags, and Last seen lives only in the sheet. Below 48rem each device is a two-line row: name and status on line one, mono IPv4 and owner on line two (for example `192.0.2.10 · alice@example.com`), with the copy button a sibling of the row's open button. Names and owners truncate with the full value in a tooltip.

Detail opens in a drawer, never a new page, so the list stays in view. Loading and empty states render inside the table frame so the page does not jump.

### Named Rules
**The Thumb Floor Rule.** Below 48rem every control is at least 44 px tall (buttons, tabs, chips, copy buttons, row hit areas; rows are 56 px) and every input, select and textarea is 16 px so iOS does not zoom. These rules are unlayered CSS so they beat the desktop `text-sm` utility.

**The One Frame Rule.** A block is either a bordered frame or a titled block, never a card inside a card. The table or list is the only frame.

## Elevation & Depth

Depth is tonal first: three surface steps (surface, raised, sunken) separated by 1 px Slate Line borders. Shadows exist at two levels only.

### Shadow Vocabulary
- **Flat** (`box-shadow: none`, border only): every frame in the work area, buttons and inputs.
- **Raised** (`box-shadow: 0 20px 56px -18px oklch(0 0 0 / 0.58), 0 4px 14px -5px oklch(0 0 0 / 0.32)`): anything floating above the page: drawer, confirm dialog, More sheet, command palette, update bar. Floating layers sit on a 50 % black scrim.

### Named Rules
**The Two Elevations Rule.** Flat with a border (cards and list frames carry the one soft `shadow-card`), or raised and floating (`shadow-raised`: drawers, dialogs, tooltips use `shadow-card`). There is no third value and no middle level for hover or emphasis.

## Shapes

Gently rounded throughout, scaled to the size of the thing: 8 px for controls (buttons, inputs, nav items, search), 12 px for frames (tables, list cards, health band, needs list, dialogs, empty states), 16 px top corners for the phone More sheet. Small inline pieces use 6 px (badges, tag chips, inline notices, nested route rows, selects) and 4 px (copy buttons, skeleton bars, inline code). Dots and filter chips are fully round. Borders are 1 px everywhere; the only 2 px line is the active tab underline. Empty states use a dashed border.

## Components

### Buttons
Quiet and compact; colour is spent only where the action is.
- **Shape:** 8 px radius, 14 px medium label, 8 × 12 px padding, 44 px minimum height below 48rem. A lucide icon (16 px, stroke 1.5) may sit beside the label, never instead of it.
- **Default:** raised surface, Slate Line border; hover deepens the fill and tints the border teal at 40 %.
- **Primary:** Signal Teal fill, Ink on Teal text; hover lightens to accent-400, active deepens to accent-600.
- **Danger:** outlined: transparent fill, 50 % red border, red text, 10 % red tint on hover. Used in lists, drawers and sheets, always last in a row of actions.
- **Danger solid:** solid red with white text, used only for the confirm button inside `Confirm`.
- **Ghost:** no fill, Mist text, sunken fill on hover. Close buttons and icon-and-label utilities.
- **Hover / Focus:** 100 ms colour transitions; focus is the global 2 px teal outline with 2 px offset. Disabled is 50 % opacity.

### Chips
- **Badge:** 6 px radius, mono 12 px, 2 × 6 px padding, no border; tones neutral (sunken + Mist), accent (15 % teal), warn (15 % amber), danger (15 % red). Tags render as badges.
- **Filter chips:** fully round, 1 px border, Mist text; selected is 50 % teal border, 15 % teal fill, teal text, medium weight. Exposed as a radio group.

### Cards / Containers
- **Corner Style:** 12 px.
- **Background:** raised surface for tables and list cards; tinted rail for the health band; 5 % amber for the needs list.
- **Shadow Strategy:** flat (see Elevation & Depth).
- **Border:** 1 px Slate Line; 35 % amber on the needs list; rail-border on the health band.
- **Internal Padding:** 16 px horizontal, 10-12 px vertical for rows and cells.

### Inputs / Fields
- **Style:** raised surface, 1 px Slate Line border, 8 px radius, 8 × 12 px padding, Mist placeholder.
- **Focus:** the border turns Signal Teal; no glow.
- **Error / Disabled:** errors appear inline as an `ErrorNote` (10 % red tint, 40 % red border, warning icon); disabled is 50 % opacity.

### Navigation
- **Rail (desktop):** 256 px, tinted, brand tile at the top, then one row per page (lucide icon at 18 px plus label). The active page gets a 15 % teal fill and semibold teal text; others are Mist and fill sunken on hover. Account and theme sit at the foot.
- **Top bar (desktop):** tinted at 90 % with blur; health word, an amber "N need you" pill, and a Search button with a `⌘K` hint.
- **Bottom nav (phone):** tinted at 95 % with blur, safe-area padded, 56 px cells of a 20 px icon over an 11 px label. Active is teal with a heavier stroke; the last cell opens the More sheet.
- **Tabs:** a horizontally scrolling strip under a hairline. The active tab has a 2 px teal underline and semibold text; the right edge fades only while more tabs sit past it, and the active tab scrolls into view.

### Drawer
Detail as a sheet. From 48rem it is a right drawer up to 576 px wide, raised, sliding in over 180 ms; below that it fills the screen. The header carries a 22 px title, an optional muted subtitle and a ghost Close button. Actions sit in a sticky footer on the raised surface, safe-area padded, with the destructive action last.

### Confirm
A 448 px raised dialog, 12 px radius, rising 8 px over 160 ms; bottom-anchored on phone. It names the thing being destroyed. Focus starts on Cancel; the only solid red button in the product is its confirm.

### Health Band and Needs List
The health band is one tinted line: health word, "N of M online", an amber "N need you" link, and "updated Ns ago" pushed to the end. On phone the header already shows Headscale's state, so the band starts at the online count. The needs list renders only when something waits. It is a 12 px frame with a 35 % amber border and 5 % amber fill, a "Waiting on you" heading in amber, and one row per item: an amber dot, a one-line reason, a muted detail line and a chevron. Each row links to the place to act.

### Status Flip (signature)
When a live update changes a device's online or expiry state, only that label flips: each letter rotates in from 90 degrees on the X axis over 180 ms, staggered 18 ms per character (capped at 240 ms), while the dot cross-fades over 300 ms. Screen readers get the new text at once. Under reduced motion the new label just appears. When the board is split into Online and Offline groups, a flip also moves that row to the other group; keyboard focus follows the row to its new place (or the group header if the row is gone), and no other row changes order.

### Motion
One easing, `cubic-bezier(0.22, 1, 0.36, 1)`, for everything: scrim fade 120 ms, drawer slide 180 ms, dialog and sheet rise 160 ms, letter flip 180 ms. Skeletons pulse softly over 1.6 s. `prefers-reduced-motion` reduces every animation and transition to nothing.

## Do's and Don'ts

### Do:
- **Do** put every status as an 8 px dot plus a word, and render absent states grey rather than red.
- **Do** tint only the shell with rail colours and keep the work area neutral.
- **Do** mark anything waiting on a person with an amber dot and an amber tint or border.
- **Do** set technical values in mono with tabular figures, copyable on click, with the value staying put while it copies.
- **Do** make destructive actions outlined red and place them last; use solid red only on the final button inside `Confirm`.
- **Do** keep controls at 44 px and form text at 16 px below 48rem.
- **Do** use lucide icons at 16 px (stroke 1.5) inline or 20 px standalone, always beside a label.
- **Do** use toasts for outcomes only (saved, renamed, failed); keep anything a person must act on inline, and never auto-dismiss an error.
- **Do** render loading skeletons and empty states inside the table frame.

### Don't:
- **Don't** put an eyebrow or kicker above a page heading.
- **Don't** mark waiting items with a coloured side bar; use the dot and tint.
- **Don't** use solid red buttons in lists, drawers or sheets.
- **Don't** add a second accent colour or use status colours as decoration.
- **Don't** add a third elevation or a hover shadow.
- **Don't** nest a card inside a card; a section is a titled block whose table or list is the only frame.
- **Don't** load a web font; the system stacks are deliberate.
- **Don't** replace a label with an icon, or let colour carry meaning alone.
- **Don't** add a component library; Drawer, Confirm and the palette are React-controlled.

**2026-10-12 (light shell):** in the light theme the desktop sidebar and the login panel are light: a white to mint wash (`--side-*` tokens, `bg-side-wash`) with a faint tailnet drawing at the bottom. The page has a faint mint-to-grey wash and cards carry `shadow-card`. Headscale's state and the needs count sit in a card at the foot of the sidebar; the top bar holds only search. The dark theme keeps the ink sidebar. The phone header and tab bar stay ink in both themes, because an installed iOS app draws white status-bar text over them. Sheets and SSH server cards lead with an icon in a soft circle; rare or destructive card actions (Unbind) sit behind a ⋮ `Menu`.

**2026-12-13 (critique pass):**
- **Thumb Floor is the box, not a pseudo-element.** Below 48rem every button, input, select, chip and icon button is 44 px tall (`h-11` / `size-11`, the CSS floor `min-height: 2.75rem`); from md up they stay 36 px.
- **Explanations live behind ⓘ.** Labels, status and the reason a control is disabled stay visible; the sentence that explains a feature moves into a `Tip` (`components/Tip.tsx`): an info icon whose bubble opens on hover, focus and tap, position: fixed so tables and sheets cannot clip it. A page heading keeps one short muted line; a destructive or privilege change is still confirmed in words.
- **Devices has seven columns at xl** when client versions are known: Tailscale sits between Owner and Routes, and a version problem is a warning icon with a Tip.
- **Destructive actions are labelled buttons** (Rename, Remove, Revoke), never icon-only; drawer footers wrap so no disruptive action becomes the biggest phone target.


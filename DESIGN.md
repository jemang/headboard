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

<!-- impeccable:design-map -->
Name: Headboard
Colors: primary: accent-400 oklch(0.8 0.13 182); secondary: attention oklch(0.84 0.13 77); tertiary: ok oklch(0.8 0.12 166); neutral: rail oklch(0.212 0.026 245) (+23 more in the sidecar)
Fonts: ui-sans-serif (display, title, body, eyebrow); ui-monospace (mono)
Type sizes: display 1.375rem, title 1.0625rem, body 0.875rem, eyebrow 0.6875rem, mono 0.75rem
Spacing: 1 4px, 2 8px, 3 12px, 4 16px, 6 24px, 8 32px
Radius: xs 4px, sm 6px, md 8px, lg 12px, xl 16px, full 9999px
North Star: "The Ops Status Board"
Rules:
- The Shell Is Tinted Rule. Only the shell (rail, top bar, phone header, bottom bar, health band) uses rail colours.
- (+8 more)
Elevation:
- Flat: none
- (+1 more)
Don't:
- Don't put an eyebrow or kicker above a page heading.
- Don't mark waiting items with a coloured side bar; use the dot and tint.
- Don't use solid red buttons in lists, drawers or sheets.
- Don't add a second accent colour or use status colours as decoration.
- Don't add a third elevation or a hover shadow.
- Don't nest a card inside a card; a section is a titled block whose table or list is the only frame.
- Don't load a web font; the system stacks are deliberate.
- Don't replace a label with an icon, or let colour carry meaning alone.
- Don't add a component library; Drawer, Confirm and the palette are React-controlled.
- Thumb Floor is the box, not a pseudo-element.
- Explanations live behind ⓘ.
- Devices has seven columns at xl when client versions are known: Tailscale sits between Owner and Routes, and a version problem is a warning icon with a Tip.
- Destructive actions are labelled buttons (Rename, Remove, Revoke), never icon-only; drawer footers wrap so no disruptive action becomes the biggest phone target.
- A short form is a `Modal`, not a block in the page.
- Two visible actions, then a dropdown.
- Every destructive action asks through `Confirm`, never `window.confirm`, including revoking a single pre-auth or API key.
- The PIN prompt names what it unlocks ("Removing a device needs your sudo PIN"), from the refused request (`ui/src/lib/sudoAction.ts`).
- ⌘K has actions: "Approve a registration…", "New Headscale user…" and the like navigate with `?do=<action>`, which the page turns into its dialog (`ui/src/lib/pageAction.ts`).
Components (20): Buttons, Chips, Navigation, Drawer, Confirm, Modal, Menu (dropdown), Select, Status Flip (signature), Motion, Primary Button, Default Button, Danger Button (outlined), Danger Solid Button, Input, Status and Badges, Filter Chips, Health Band, Needs List, Rail Navigation
Map: ui/src/components/ui.tsx
Map: ui/src/components/Tip.tsx
Map: ui/src/lib/sudoAction.ts
Map: ui/src/lib/pageAction.ts
Full: .impeccable/design-full.md (read a section when you need its detail)

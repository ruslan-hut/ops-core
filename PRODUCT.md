# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Two primary audiences share the core screens, and neither outranks the other:

- **Employees** open Today, My tasks and Work several times a day, on a desktop and on a phone, to accept a task or send it back, do it, report progress and hand it in.
- **Chiefs and team leads** hand out work, review it, and watch overdue and blocked work across the units they head or lead.

When a trade-off pits them against each other, neither wins by default: look for a role-aware view or progressive disclosure before making one side pay.

Secondary: system administrators (a dense, desktop-first console), people who prepare payment requests, the marketing team (the influence module), editors of the knowledge graph, responsibility matrix and wiki, and the people admitted to the closed sections: the 1C audit and office PC security.

## Product Purpose

OpsCore is a company's internal operations system: tasks, projects, a wiki, business processes, routines, the responsibility map and the org structure in one self-hosted web app. It covers the path from "who is responsible for this" to "it is done and accepted".

Success is **daily adoption**: people keep their work here instead of in chats and spreadsheets. Low friction matters more than adding strictness.

## Positioning

A task tracker whose authority comes from the company's real org structure. Units, positions, heads and team leads are pushed from 1C, so who sees, assigns and manages work follows staff changes instead of hand-kept roles. It works alongside 1C and does not replace it.

## Operating Context

- Used through the working day on office desktops and on phones; installs as a PWA. Cached data can be read offline; changes need a connection.
- Screens update in real time over a WebSocket.
- Telegram is a second surface for people who link a chat: morning digest, escalations, acceptance requests, moving a task on. Its links land on Today and on tasks.
- External AI agents work through MCP with the rights of the person who connected them, or under an agent account of their own. An agent account carries on the tasks it filed but signs nothing off.
- 1C owns the org structure, employees, and the status and approval of payment requests. The process catalog and responsibility matrix are imported from spreadsheets and can be edited by hand.
- Documents are written in Markdown, uploaded, or imported from Notion, Google Docs and Miro.

## Capabilities and Constraints

- Core flow: draft → handed over → accepted or sent back → in progress → review → closed. A task with a reviewer is closed only by the reviewer or an administrator.
- A task is created with a title, a deadline and an assignee. The reason and success criteria are asked for later, before unpacking: more required fields at creation hurt adoption.
- Permissions, status transitions and money are decided on the server. The client may hint and explain, never decide.
- The org structure is read-only here. Unresolved references are shown as unlinked, never blocked on.
- What a person may not open is reported as not found, not as forbidden.
- AI output is always a draft until a person submits it. The bot-guide refuses closed data and says so when it cannot answer.
- Payment requests: the invoice is compared with the request in 1C. By default the check only writes remarks, and finance hands the payment over to the bank from 1C; returning and paying automatically has to be switched on. A request without an invoice goes to manual control and is not shown as an error.
- OpsCore can be the sign-in for the company's other services (OpenID Connect). An administrator grants each person a role per service; that role carries no rights in OpsCore.
- Every screen works at 360px. Documented exceptions: Administration (desktop-first; a phone gets the overview and reading) and Marketing (desktop-only, light theme).
- Interface languages are Ukrainian (source) and English. No hardcoded strings.
- Terminology: "department" (UI «відділ») is a top-level group of the staffing schedule; "unit" (UI «підрозділ») is a part of it. "Mine" means work I do or must review, not work I only authored. A team lead is not a chief.
- The repository is public: no real company, client or employee names, contacts or hosts in code, docs, demo data or screenshots.

## Brand Commitments

- The product name is OpsCore. The name of the company running it comes from configuration and is never hardcoded.
- App icons: `app-icons/`, `web/public/icons/`.
- The incumbent design system is binding: `CLAUDE.md` ("Frontend design system rules") and `docs/DESIGN_POLICY.md`, implemented in `web/src/ui/`.
- The Marketing section deliberately keeps the look its team already uses: `docs/INFLUENCE_PULT_DESIGN.md`. The exception does not extend beyond it.

## Evidence on Hand

- Demo organisation and tasks: `api/cmd/devseed` (accounts are listed in `README.md`). The seed is small; judge density against realistic volumes, such as thirty tags and several units.
- In-app help articles: `web/public/assets/wiki/{en,uk}/`.
- User handbook: `docs/SYSTEM_OVERVIEW.md`, partly historical; the README, `CLAUDE.md` and `docs/API.md` win where they differ.
- There are no testimonials, usage metrics or case studies in the repository. Do not invent any.

## Product Principles

1. **Low friction first.** Ask for the least that makes an action possible, and defer the rest to the moment it is needed.
2. **Content before controls.** A person sees their work before the tools for filtering it.
3. **Explain what is unavailable.** Where the interface shows an action a person cannot take, it says why.
4. **One rule, one place.** The same question ("mine", "my team", who has access) gets the same answer on every screen, in Telegram and through the API.
5. **A person decides.** Automation drafts, reminds and checks; people accept, sign off and publish.

## Accessibility & Inclusion

Standard: **WCAG 2.2 AA** for audits and new screens, covering contrast in both themes, keyboard access, visible focus and target size. This is the bar to hold work to, not a claim that every existing screen has been audited against it.

Existing support to preserve: reduced motion, high contrast (`prefers-contrast: more`), focus trapping in overlays, touch targets of at least 32px in toolbars and sheets (40px for inputs, selects and icon buttons). Marketing's exception covers looks and mobile layout.

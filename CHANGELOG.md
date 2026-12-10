# Changelog

## [1.4.0] - 2026-12-09

### Added
- **HTB Labs interactive console (`[3] HTB Labs`)**: browse Starting Point (Tier 0–2), Active, and Retired machines with dynamic scope/difficulty/OS/status filters and live search.
- **Kali Linux one-click VPN + Spawn + Enumeration pipeline (`[a]`)**:
  - Downloads and manages matching `.ovpn` profiles (`starting_point` vs `labs`) in background without cluttering user directories with forced workspace folders.
  - Automatically terminates any conflicting active HTB machine, spawns the selected target, resolves its unique live IP, and runs a fast 2-phase `nmap` pipeline with live partial port streaming into the TUI.
  - Integrated `[s]` SearchSploit lookup per discovered service on Kali Linux.
- **HTB Labs ↔ HTB Academy bridge (`[m]`)**: shows official recommended Academy modules and skill tags on machine cards/automation panels (with `[LOCAL]`/`[%]`/`[FREE]` badges) and jumps straight into Academy with modules pre-selected (and `Esc` returning cleanly to the originating machine).
- **Automatic Official HTB Writeup linking & Writeups tab (`[2] Writeups`, `[b]`)**: links Starting Point and Retired machines to HTB official walkthrough PDFs (`/api/v4/machine/writeup/{id}`) with clean web fallback and creator catalog (`writeups-catalog.json`) + local `[l]` overrides, plus `HTB-Labs-PORTFOLIO.md` export (`[e]`).
- **Cross-OS `.env` reuse & WSL support**: normalizes Windows/WSL output paths automatically and merges missing auth tokens from the global config directory.

### Changed
- Redesigned machine detail sidebar (`renderMachineCard`), grouped bottom shortcut footers (`ACCIONES` / `FILTROS`), calmer secondary scope tabs (`F1`–`F4`) with dynamic filtered counts, and updated main home header to `PICK YOUR MODE`.
- Safe cross-platform URL opener (`rundll32.exe` / `wslview` / `xdg-open` / `termux-open-url`) supporting long presigned URLs.

### Fixed
- Prevented HTB `/machine/profile/{name}` from leaking another active machine's IP onto inactive targets.
- Prevented background auto-start errors or Caps Lock from capturing or ignoring keyboard shortcuts.
- Avoided truncated Nmap XML read warnings and mixed cross-IP scan results.

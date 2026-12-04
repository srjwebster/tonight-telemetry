# Tonight in the Verse · Telemetry Helper

**Let your Star Citizen planner know where you are tonight — without typing a thing.**

[Tonight in the Verse](https://tonightintheverse.srjwebster.com) is a pocket guide to Star Citizen: set a goal, spin for something to do tonight that fits your ships, standing and time, and track your evening's session.

This small Windows companion sits quietly in your system tray near the clock and shares live context from your running game directly with Tonight in the Verse in your browser.

---

## What it does for your evening

- **Spins closer to home** — Reads your current planet, station or star system so Tonight in the Verse favours work nearby and tells you straight away whether a job is right here or a jump away.
- **Respects your CrimeStat** — Sees your live CrimeStat and holds back lawful contracts you cannot take right now, instead of sending you into station turrets.
- **Spots what you're flying** — Recognises your current ship, tells you when you are already sitting in the right one for a job, and offers to add new ships to your hangar in one click.
- **Keeps your log up to date** — Watches your tracked contract and aUEC balance so you can log a completed job as done the moment you finish it.
- **Lives quietly in your tray** — Minimize or close the window to tuck it out of your taskbar. Click the tray icon anytime to see your live status or launch **Tonight in the Verse** in your browser.

---

## Getting started

### 1. Download
Grab the latest release from [**Releases**](../../releases/latest):

- **`tonight-telemetry-setup.exe`** — Standard Windows installer (installs into your user folder, no administrator prompt, optional *Start with Windows*).
- **`tonight-telemetry.exe`** — Portable single-file executable (nothing to install).

> **Windows SmartScreen note:** Current preview builds are unsigned, so Windows may show *"Windows protected your PC"* on first run. Click **More info → Run anyway**, or verify the SHA-256 checksum against `SHA256SUMS.txt` on the release page:
>
> ```powershell
> Get-FileHash .\tonight-telemetry-setup.exe -Algorithm SHA256
> ```

### 2. Turn on telemetry in Star Citizen
- **Alpha 5.0+ (PTU / LIVE):** Add `server.game.telemetry.enabled=1` to your `user.cfg`.
- **Alpha 4.10.x:** Set the Windows environment variable `GRPC_CLIENT_SERVER_ENABLED=true`.

### 3. Connect in your browser
1. Open the **Tonight in the Verse · Telemetry Helper** (or click **Open Tonight in the Verse** right inside the applet).
2. On **Tonight**, expand **Live game link · off** and click **Connect to game**.

---

## Privacy & safety

- **Strictly read-only:** Only listens to Star Citizen's built-in local telemetry stream. It never reads game memory, modifies game files, or sends inputs to the game.
- **Your handle stays private:** Your character/account name is never exposed to the browser or written to logs.
- **Stays on your PC:** Everything runs locally between Star Citizen and your own browser tab.
- **Automatic updates:** Checks GitHub Releases and verifies every download against `SHA256SUMS.txt` before updating (can be switched off in the applet or with `--no-auto-update`).

---

## For developers

<details>
<summary>Architecture, CLI flags and building from source</summary>

- **How it works:** Connects to Star Citizen's local gRPC stream (`127.0.0.1:2942`, `sc.game.telemetry.v1.GameTelemetryService/TelemetryStream`), distils location, CrimeStat, aUEC, vehicle, and tracked contract into nullable JSON over WebSocket (`ws://127.0.0.1:2943/ws`), and pulls the live design system CSS from `https://tonightintheverse.srjwebster.com/design/system.css` (with an embedded fallback).
- **Flags:**
  - `--minimized` — Start hidden in the system tray
  - `--headless` — Run in CLI mode with no window or tray icon
  - `--mock` — Emit simulated Star Citizen telemetry without launching the game
  - `--no-auto-update` — Disable automatic update checks
  - `--allow-origin=...` — Comma-separated extra browser origins to allow (or `*`)
- **Build from source (Docker):**
  ```bash
  ./build.sh
  ```
  Outputs `dist/tonight-telemetry.exe`, `dist/tonight-telemetry-setup.exe`, `dist/tonight-telemetry-linux-amd64`, and `dist/SHA256SUMS.txt`.

</details>

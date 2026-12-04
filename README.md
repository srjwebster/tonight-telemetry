# Tonight in the Verse · Telemetry Helper

A small Windows tray helper for [Tonight in the Verse](https://tonightintheverse.srjwebster.com), a pocket guide to Star Citizen where you set a goal and spin for something to do tonight that fits your ships, standing and time.

Run this alongside the game to share your live location, CrimeStat, current ship, wallet and tracked contract with the guide in your browser.

## What it does

- Reads your current station, planet or star system. With the edition set to **Anywhere**, spins favour work nearby, and each entry shows whether a contract is right here, in the same system or a jump away between Stanton, Pyro and Nyx. You can also focus the guide on your current system in one click.
- Checks your live CrimeStat and leaves out lawful contracts you cannot take while hot, or unlawful ones you do not meet the CrimeStat for.
- Recognises the ship you are flying. Tips prefer the ship you are already sitting in when it fits the activity, rather than sending you back to an ASOP terminal for another, and any ship missing from your Hangar can be added in one click.
- Watches your aUEC on hand and the contract tracked on your mobiGlas. You can sync your wallet to your Record for trade loops and savings goals, and when a tracked contract finishes or pays out in game, Tonight prompts you to log it as done with the payout.
- Runs in the Windows system tray. Minimising or closing the window hides it from the taskbar, and clicking the tray icon shows your status or opens **Tonight in the Verse** in your browser.

## Getting started

### 1. Download

Get the latest build from [Releases](../../releases/latest):

- `tonight-telemetry-setup.exe` installs into your user folder with no administrator prompt and an optional **Start with Windows** setting.
- `tonight-telemetry.exe` is a portable single-file executable with nothing to install.

> **Windows SmartScreen.** Preview builds are unsigned, so Windows may show "Windows protected your PC" on first run. Click **More info → Run anyway**, or check the SHA-256 hash against `SHA256SUMS.txt` on the release page:
>
> ```powershell
> Get-FileHash .\tonight-telemetry-setup.exe -Algorithm SHA256
> ```

### 2. Turn on telemetry in Star Citizen

- **Alpha 5.0+ (PTU / LIVE):** add `server.game.telemetry.enabled=1` to your `user.cfg`.
- **Alpha 4.10.x:** set the Windows environment variable `GRPC_CLIENT_SERVER_ENABLED=true`.

### 3. Connect in your browser

1. Open **Tonight in the Verse · Telemetry Helper** (click **Open Tonight in the Verse** inside it to jump straight to the site).
2. On **Tonight**, open **Live game link · off** and click **Connect to game**.

## Privacy and safety

- Read-only. It listens only to Star Citizen's built-in local telemetry stream and never reads game memory, edits game files or sends inputs to the game.
- Your character and account name are never passed to the browser or written to logs.
- Everything stays on your PC between Star Citizen and your browser tab.
- Automatic updates check GitHub Releases and verify every download against `SHA256SUMS.txt` before replacing the file. You can switch this off in the helper or with `--no-auto-update`.

## For developers

<details>
<summary>Architecture, CLI flags and building from source</summary>

**How it works.** Connects to Star Citizen's local gRPC stream (`127.0.0.1:2942`, `sc.game.telemetry.v1.GameTelemetryService/TelemetryStream`), distils location, CrimeStat, aUEC, vehicle and tracked contract into nullable JSON over WebSocket (`ws://127.0.0.1:2943/ws`), and pulls the live design system CSS from `https://tonightintheverse.srjwebster.com/design/system.css` (with an embedded fallback).

**Flags**

- `--minimized`: start hidden in the system tray
- `--headless`: run in CLI mode with no window or tray icon
- `--mock`: emit simulated Star Citizen telemetry without launching the game
- `--no-auto-update`: disable automatic update checks
- `--allow-origin=...`: comma-separated extra browser origins to allow, or `*`

**Build from source (Docker)**

```bash
./build.sh
```

Outputs `dist/tonight-telemetry.exe`, `dist/tonight-telemetry-setup.exe`, `dist/tonight-telemetry-linux-amd64` and `dist/SHA256SUMS.txt`.

</details>

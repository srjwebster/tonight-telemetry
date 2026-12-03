# Tonight in the Verse · Telemetry Helper

A small, read-only local companion that connects to Star Citizen's local gRPC telemetry server (`127.0.0.1:2942`) and exposes a safe, nullable JSON feed over WebSocket (`ws://127.0.0.1:2943/ws`) for Tonight in the Verse in your browser.

- **Read-only:** only subscribes to `sc.game.telemetry.v1.GameTelemetryService/TelemetryStream`. Never sends game actions or reads game memory/files.
- **Privacy-preserving:** never emits your handle/player name, even if the game sends `player_name`.
- **Resilient across patches:** unknown proto fields are ignored by `proto3`, and every JSON field is nullable so partial or older game builds (such as 4.10.x) degrade cleanly.

## Windows installation & usage

Download from [Releases](../../releases/latest):

- `tonight-telemetry-setup.exe` — user-level Windows installer (installs into `%LOCALAPPDATA%\Tonight in the Verse\Telemetry`, no administrator prompt)
- `tonight-telemetry.exe` — standalone portable Windows x64 executable

The v0.1.0 builds are unsigned, so Windows SmartScreen may prompt: click **More info → Run anyway**. You can verify the download against `SHA256SUMS.txt` on the release page:

```powershell
Get-FileHash .\tonight-telemetry-setup.exe -Algorithm SHA256
```

### Turn on telemetry in Star Citizen

- **Alpha 5.0+ (PTU/LIVE):** add `server.game.telemetry.enabled=1` to your `user.cfg`.
- **Alpha 4.10.x:** set the environment variable `GRPC_CLIENT_SERVER_ENABLED=true`.

Then start `tonight-telemetry.exe`, open Tonight in the Verse in your browser, expand **Live game link · off**, and click **Connect to game**.

## Building from source

Nothing needs to be installed on the host. Build inside Docker:

```bash
./build.sh
```

Outputs in `dist/` (ignored by git):
- `tonight-telemetry.exe` — portable unsigned Windows x64 executable
- `tonight-telemetry-setup.exe` — unsigned user-level NSIS Windows installer
- `tonight-telemetry-linux-amd64` — Linux binary for automated tests
- `SHA256SUMS.txt` — SHA-256 checksums

## Running locally with mock data

```bash
./dist/tonight-telemetry-linux-amd64 --mock --log-frames
```

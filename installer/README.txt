Tonight in the Verse — Telemetry Helper

A small read-only bridge between Star Citizen's local telemetry stream
(127.0.0.1:2942) and Tonight in the Verse in your browser (ws://127.0.0.1:2943/ws).

Turn on telemetry in Star Citizen:
- Alpha 5.0+ (PTU/LIVE): add `server.game.telemetry.enabled=1` to your `user.cfg`.
- Alpha 4.10.x: set the environment variable `GRPC_CLIENT_SERVER_ENABLED=true`.

Use with Tonight in the Verse:
1. Run `tonight-telemetry.exe` (minimizing or closing the window hides it to the system tray near the clock).
2. Click "Open Tonight in the Verse" in the window or tray menu.
3. Expand "Live game link · off" on Tonight (or in Record) and click "Connect to game".

Useful flags:
  --minimized          Start hidden in the system tray
  --headless           Run in CLI mode with no window or tray icon
  --mock               Emit simulated telemetry so you can test without the game open
  --game 127.0.0.1:2942
  --listen 127.0.0.1:2943
  --allow-origin=...   Comma-separated extra browser origins to allow (or * for any)
  --log-frames         Print live decoded changes to the console

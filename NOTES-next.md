# Action Tunnel (next)

- Remote screen (Windows): match `ActionTunnel.Desktop`'s `System.Memory`/`System.Buffers`/`System.Numerics.Vectors`/`System.Runtime.CompilerServices.Unsafe` package versions to `ActionTunnel.Sensors` (built into the same folder) and auto-generate binding redirects in `ActionTunnel.Desktop.exe.config`, fixing the `FileLoadException` crash when remote-screen sound is on.
- Remote screen (Windows): route ffmpeg-capture frames (AV1, VP9, VP8) through `SendRaw` so they share `sendLock` with the audio thread instead of triggering concurrent `ClientWebSocket.SendAsync` errors.
- Remote screen (Windows): isolate the Opus encoder loop (`NoInlining`) so encoder load/JIT failures report an error instead of crashing the helper, log unhandled `--rtc-agent` exceptions to `webview2.log`, and include the speaker format when WASAPI loopback returns `0x88890008`.

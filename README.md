# FretTTY

English · [日本語](README.ja.md)

**Experimental guitar amp for Linux.** Play through a local Neural Amp Modeler (NAM) capture, build a Rig in the terminal and watch input and output peaks. Supply your own NAM files and any impulse responses (IRs) you want to use. The silent demo and dry input need neither.

[Silent demo](#try-without-audio) · [Install](#install-on-linux) · [Connect your guitar](#play-through-your-own-hardware) · [Guides](#guides) · [Troubleshooting](#troubleshooting)

![FretTTY silent demo showing the Sunset Crunch pedal, amp and cab, Gate, GAIN and EQ, level meters and shortcuts](docs/images/amp-demo.png)

*Amp view in a 112×28 terminal. Keys `1`–`5` select Gate, GAIN, Bass, Middle and Treble from left to right. The numbers in brackets are toggle keys. Press `6` to bypass Gold Drive and press it again to bring it back.*

## Try without audio

Run this from the source root with GNU Make, [Go 1.27.5 or newer](go.mod) and an interactive terminal. The first build may download Go modules.

```sh
make demo
```

The demo uses synthetic input and never opens an audio device. It starts muted. Press `u` to see the POST meter move as in the screenshot. Try 100×28 or larger for two columns, 80×24 for one column or 38×10 at minimum.

| Try it in the demo | Default keys |
|---|---|
| Choose a fictional tone | `o`, then ↑/↓ and Enter |
| Adjust [amp GAIN](docs/amp.md#amp-gain) | `2`, then ←/→ for less or more drive. Enter toggles level trim. |
| [Try delay, compression and chorus](docs/demo.md#try-fx) | F5 cycles effects. Space toggles the selected effect from any row. |
| Set the input gain to −3 dB | `m` to mute, ↑ to select INPUT, `=`, type `-3`, then Enter |
| Switch between Amp and [Play](docs/playing.md#levels-and-play-view) | F12 |
| Find a command or see the current keys | Ctrl+K for commands, `?` for help, F1 or `:` for navigation |
| Save [display preferences and shortcut assignments](docs/amp.md#display-and-shortcut-preferences) | Ctrl+G, then `s` to save or Esc to cancel |
| Quit | `q`, then confirm discard if prompted |

Mute before typing or assigning keys. In a live session, muting stops recording. [Demo Rigs](docs/demo.md) disappear on exit. Saved display preferences and shortcuts carry over to future sessions.

With local files, use Ctrl+F to [search My Tones](docs/models.md#find-a-sound) where available. Press Enter to apply the search without loading a file. In the results list, press `f` to star a file or `s` to cycle views. Back on Amp with a loaded model or Rig, `s` or Ctrl+S opens Rig save.

## Install on Linux

Install GNU Make and Go 1.27.5 or newer, then run one target from the source root. Both audio builds require a C compiler.

| Target | Use it for |
|---|---|
| `make install-go` | Live audio with the Go NAM engine. |
| `make install` | Live audio with [A2 SIMD setup](docs/bench.md#a2-simd-setup) and Go fallback. Verifies the pinned engine and installs `fretty.LICENSE` and `fretty.NOTICE` alongside the binary. |
| `make install-offline` | Silent demo and local tone tools without a C compiler. |

All three replace `~/.local/bin/fretty` by default. Installation needs no sudo and leaves your configuration and library untouched. Use `PREFIX=/absolute/path` or `BINDIR=/absolute/path` for a different destination and `DESTDIR=/absolute/staging/path` for packaging.

Examples assume `~/.local/bin` is on your PATH. To run from source, use `make build-audio` for audio or `make build` for offline use. Both write `bin/fretty`. Substitute `./bin/fretty` for `fretty` below.

Run `fretty version` to see `NAM build: A2 SIMD` or `NAM build: Go`. Both builds automatically use [WaveNet AVX2](docs/architecture.md#wavenet-inference) for supported fixed-width models on AVX2-capable amd64 CPUs. To check which backend a specific model uses, run `fretty model check --file PATH.nam`. Startup and the MODEL row show the active backend. Mixed means the stages use different backends or variants. Use `make build-a2` and `./bin/fretty-a2` to try the A2 build without installing it.

## Play through your own hardware

Start in **BYPASS** to hear your dry guitar. You need an interactive terminal and PulseAudio or PipeWire with PulseAudio compatibility. Guided setup requires `pactl` from PulseAudio 16 or newer with JSON support. Otherwise use [manual configuration](#manual-configuration).

Run `fretty doctor` or `fretty doctor --file PATH` to inspect the build, config, device name format, configured library folders, model file readability and recording location before playing. Exit status 1 indicates a problem. A missing recording directory is reported without creating it. Device availability, model compatibility, write access and filesystem features still need separate checks.

### Set up or change audio devices

Run `fretty config setup` for first use or to change devices. It lists devices without changing system defaults or starting playback.

1. Choose **Audio input**, **Input channel** and **Stereo output**. Use ↑/↓ to change the number or type it directly, then press Enter. Enter alone keeps the **[current]** choice when available. **Channel 1** saves `input_channel = 0`.
2. In **Review & save**, verify the devices and file path. Press Enter to save, `b` then Enter to choose again, or Esc or Ctrl+C to cancel.

First use creates a private BYPASS configuration at 48 kHz with 128-frame blocks. Subsequent runs update only the device names and input channel in your user `config.toml`, preserving models, calibration, comments and all other settings. After changing inputs, check that any saved `auto_nam_dbu` still matches the input and gain. Setup leaves system files and symlinks untouched.

### Every time you play

1. **Turn down the physical volume.** Check the guitar input and speaker or headphone connections. Turn **DIRECT MONITOR** and **LOOPBACK** off.
2. Run `fretty tui`. Confirm **Muted** and silence. Pluck softly and check PRE. If it clips, lower the interface input gain.
3. Press `u` to listen. Press `m` to mute and confirm silence before changing connections or switching windows. Audio can continue in the background. Press `q` to quit.

To [try a NAM](docs/models.md), press `m` then `o` for Tones. Choose a capture with ↑/↓ or **Open local .nam…** and press Enter. Check silence and PRE again before pressing `u`. You can play without saving a Rig.

### Manual configuration

See the [configuration reference](docs/configuration.md) for all settings, defaults, examples and validation errors.

Use this route if JSON discovery is unavailable or you prefer to choose the names yourself.

```sh
fretty config init
pactl list sources
pactl list sinks
```

At the path printed by init, edit the [TOML template](internal/config/example.toml). Replace `YOUR_INPUT` with the exact source **Name** for the guitar input and `YOUR_OUTPUT` with the exact **Name** of a stereo sink. Choose physical input over a monitor source. Set a zero-based `input_channel` if you need a channel other than the first and leave `model_file` empty for BYPASS.

Run `fretty config validate --playback` before following the [muted startup steps](#every-time-you-play). It checks file format and explicit device names without testing devices, stream formats, models or sound. Plain `config validate` checks the configuration format, including when the template still has placeholders for offline use.

### Optional live guitar processing

In `[audio]`, set `room_percent = 8` for a short stereo room without an IR file. The range is 0–100 and the default is dry. Two all-pass filters on each wet input spread early reflections. The room also affects dry input with no model. Global bypass and tuner monitoring fade it out. Click and drums stay dry.

For automatic NAM input trim, set `auto_nam_dbu` in the same section to the measured analog level in dBu that reaches digital full scale at your current interface gain (−40 to +40). Omit it if unknown. A guitar peak in dBFS cannot supply this value. Check the startup trim while muted. A nonzero first-stage IN overrides auto trim. Returning IN to 0 dB restores it, which can change volume substantially. Mute before switching between manual and automatic IN. See [calibration rules](docs/architecture.md#live-guitar-processing).

The room effect is for live input only. The [offline Rig comparison and sound check](docs/rig.md#compare-rigs-and-nam-oversampling) also use `auto_nam_dbu`. Neither setting changes saved Rig files.

After the [hardware checks](#every-time-you-play), the standalone `fretty nam` player now tries **2×** before opening the stream. Use `fretty nam --oversample 1` to keep the original processing and skip this timing probe. The TUI still starts at 1× so you can edit tones.

For a saved Rig, try `fretty tui --rig NAME.json --oversample 2`. Both 2× and 4× add 1 ms per serial NAM when applied. Each falls back to 1× if the requested factor fails the [timing checks](docs/architecture.md#nam-2x). You can also [compare two factors](docs/playing.md#compare) on the same capture with matched levels.

Use `--oversample auto` to measure 4× before playback and try 2× if 4× exceeds the budget. Auto uses the first candidate that passes, or 1× if neither passes. The MODEL row shows the selected factor and backend, for example `[Auto→4x Go]`. The factor stays fixed while playing the same Rig.

### Configuration paths

Setup and init use `$XDG_CONFIG_HOME/fretty/config.toml`, falling back to `~/.config/fretty/config.toml` for an empty, unset or relative base. If absent, lookup tries absolute entries in `$XDG_CONFIG_DIRS` (default `/etc/xdg`) in order. First match wins. Files are never merged. Pass `--file PATH` immediately after `tui`, `config validate`, `config validate --playback` or `config paths` to select TOML or [legacy JSON](examples/config.json) explicitly.

Set `model_dir`, `ir_dir`, `preset_dir` and `rig_dir` above `[audio]`. Relative directories start at the config file. Relative `model_file` starts at `model_dir` or, if unset, at the config file. Absolute paths stay absolute. Neither `~` nor environment variables expand inside TOML.

## Guides

| I want to… | Guide |
|---|---|
| Practice without hardware | [Silent demo exercises](docs/demo.md) |
| Try or keep a capture | [My Tones](docs/models.md) |
| Learn from blind A/B choices | [Personal Tone Profile](docs/playing.md#personal-tone-profile) · `fretty profile show` |
| Compare saved Rigs on your playing | [`fretty recording compare` for offline measurements, reamp loops and blind A/B](docs/playing.md#reamp-a-di) |
| Add delay, compression or chorus | **F5** from Amp with a Rig or NAM · [FX controls](docs/amp.md#digital-delay-compressor-and-chorus) |
| Practice with a local backing track | **Ctrl+P** in Amp or Play · [A–B loops, speed and count-in](docs/practice.md) |
| Tune while muted | **t** opens the [tuner](docs/playing.md#tuner). Pluck one string and wait for **◆ OK**. |
| Set tempo or record | [Click and drums](docs/playing.md#click) · [Recording](docs/playing.md#recording) with **v** for stereo or **Alt+V** for stereo and DI together |
| Change the signal chain or save a sound | [Amp controls](docs/amp.md) · [Save a Rig](docs/amp.md#save-the-current-amp-sound-as-a-rig) |
| Match gain and EQ to a target | [Tone matching](docs/tone.md#tone-matching) · [Reference WAV](docs/tone.md#match-a-reference-wav) |
| Find similar local NAMs | [Library F9](docs/rig.md#find-similar-nams) · [CLI and MCP](docs/tone.md#find-similar-local-nams) |
| Manage Rigs or use footswitches | [Rig Library](docs/rig.md) · [Scenes and setlists](docs/performance.md) · [MIDI](docs/midi.md) |
| Compare amps on your own playing | [Select a private DI for MCP](docs/tone.md#compare-on-my-playing) |
| Plan a tone with AI | [AI and MCP](docs/tone.md) · [OpenCode 日本語ガイド](docs/opencode-ja.md) |
| Investigate performance or contribute | [Diagnostics and benchmarks](docs/bench.md) · [Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md) |

AI tools are optional. The default tools are silent and read-only. Model metadata may reach the host.

## Troubleshooting

- **No PRE** — check the cable, selected source and channel. **PRE clips** — reduce hardware gain. **POST clips** — lower output gain or stage levels.
- **No sound** — check the build, mute state, stereo sink and physical volume. Recheck exact device names after reconnecting.
- **PipeWire dropouts** have been heard in [hardware tests](docs/tui-meter-device-test.md). Try `fretty tui --block-frames 256` for one comparison with the same setup. This leaves the template at 128 frames. The server may negotiate different periods. The problem remains open.
- **Tested example** — ZOOM AMS-22 left input to Realtek ALC289 stereo speakers worked for [dry input](docs/pr1-5-device-test.md) and [NAM](docs/nam-device-test.md). Other hardware is unverified.

[Apache-2.0 code license](LICENSE). Models, IRs and external test assets have separate terms. No service affiliation or redistribution rights are implied.

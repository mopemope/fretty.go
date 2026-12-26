# FretTTY configuration

Use `fretty config setup` to [choose devices](../README.md#set-up-or-change-audio-devices) or `fretty config init` to create the [editable template](../internal/config/example.toml) without overwriting an existing file. Both target your user `config.toml`. Running setup again preserves settings other than the two device names and input channel. Recheck calibration after changing inputs or interface gain.

## Which file is active?

Run `fretty config paths` to see the selected file and resolved paths. FretTTY uses the first match and never merges files.

1. An explicit `--file PATH` selects just that file. For example, use `fretty config paths --file ./practice.toml`.
2. Otherwise, FretTTY looks for `$XDG_CONFIG_HOME/fretty/config.toml`. An unset, empty or relative base gives `~/.config/fretty/config.toml`.
3. If the user file is absent, FretTTY checks `fretty/config.toml` under each absolute directory in `$XDG_CONFIG_DIRS`, in order. The default is `/etc/xdg`.

Use a regular file up to 64 KiB. The `.toml` extension selects TOML. Other extensions select [legacy JSON](../examples/config.json). Unknown keys are errors.

## Minimal setup

This TOML starts the TUI in BYPASS. Replace both placeholders with the exact **Name** fields from `pactl list sources` and `pactl list sinks` before playback. Choose a physical guitar input and a stereo output. Follow the [muted startup checklist](../README.md#every-time-you-play) each time.

```toml
schema_version = 1

[audio]
input_device = "YOUR_INPUT"
output_device = "YOUR_OUTPUT"
```

## Top-level settings

Put these keys **before** `[audio]`. An empty directory string leaves that directory unset. Relative directories start at the configuration file's directory. Absolute paths stay absolute. FretTTY does not expand `~` or environment variables in file values.

| Key | Type | Required or default | Meaning |
| --- | --- | --- | --- |
| `schema_version` | Integer | Required | Only `1` is supported. |
| `model_dir` | String | `""` | Base directory for NAM captures. |
| `ir_dir` | String | `""` | Base directory for impulse responses referenced by Rigs. |
| `preset_dir` | String | `""` | Base directory for `--preset` filenames. |
| `rig_dir` | String | `""` | Base directory for `--rig` filenames and saved Rigs. |
| `model_file` | String | `""` | Startup NAM path. A relative path uses `model_dir` if set, otherwise the configuration file's directory. Empty selects no startup model. |

## Audio settings

The `[audio]` table is required. In **JSON**, also supply `input_channel`, `sample_rate_hz` and `block_frames` explicitly. Omit unused optional keys instead of writing `null`.

| Key | Type | Required or TOML default | Meaning and allowed values |
| --- | --- | --- | --- |
| `input_device` | String | Required | Nonempty PulseAudio source name. |
| `output_device` | String | Required | Nonempty PulseAudio sink name. |
| `input_channel` | Integer | `0` | One mono input channel, numbered from zero. Channel 1 in setup is `0`. Choose a channel the source provides. |
| `sample_rate_hz` | Integer | `48000` | Only 48 kHz is supported. |
| `block_frames` | Integer | `128` | Frames per block. Choose `64`, `128`, `256` or `512`. |
| `room_percent` | Integer | `0` | Stereo room mix from 0 (dry) to 100. Also affects live guitar without a model. |
| `auto_nam_dbu` | Number | Omitted (off) | Measured analog input level in dBu at digital full scale, from −40 to +40 inclusive. Zero is a valid measurement. |

**Latency and CPU.** At 48 kHz, 128 frames span about 2.67 ms. This is one block, only part of the total latency. Try 64 for a shorter block if processing keeps up. Smaller blocks increase callback frequency and leave less time per call. If you hear dropouts, try 256 or 512 and check [diagnostics](bench.md). Increasing the block size adds buffering time and does not directly improve tone quality.

**Live sound.** Try `room_percent = 8` for a subtle room effect. Leave `auto_nam_dbu` out unless you measured the interface at its current gain. Guitar peaks in dBFS cannot provide this number. A nonzero manual IN on the first stage overrides automatic trim. Mute before returning IN to 0 dB because automatic trim can change the level substantially. The room effect applies only to live guitar. Both `rig compare` and `rig check --sound` use the configured `auto_nam_dbu` offline. See [calibration rules](architecture.md#live-guitar-processing).

## Startup NAM, Preset or Rig

For one capture with a little room and a larger block, adapt this example. With the user file at `~/.config/fretty/config.toml`, the model resolves to `~/.config/fretty/models/clean.nam`.

```toml
schema_version = 1
model_dir = "models"
model_file = "clean.nam"
ir_dir = "irs"
preset_dir = "presets"
rig_dir = "rigs"

[audio]
input_device = "YOUR_INPUT"
output_device = "YOUR_OUTPUT"
block_frames = 256
room_percent = 8
```

To reuse those folders with saved sounds, set `model_file = ""` or remove the key. A nonempty value conflicts with `--preset`, `--rig`, `--compare` and the `bypass` command.

- A Preset supplies one NAM and initial input and output gains. With the folders above, `--preset clean.json` selects `presets/clean.json`.
- A [Rig](rig.md#files-and-playback) defines a signal chain, including stages such as NAM and cabinet IR. With the same folders, `--rig clean.toml` selects `rigs/clean.toml`.

For either flag, a leading `./` or `../` or an unset directory makes the path relative to the working directory. Inside a Preset or Rig, relative asset names use `model_dir` or `ir_dir`. A leading `./` or `../` or an unset asset directory makes them relative to the containing Preset or Rig. There is no fallback search on a miss.

## Validate without opening audio

```sh
fretty config validate
fretty config validate --playback
fretty config paths
```

Append `--file ./practice.toml` to any line to check a specific file. Plain validation checks syntax, keys, types and ranges and accepts template placeholders. The playback check also validates device name syntax. Neither check opens a stream, verifies device availability or channel count, or loads models and IRs.

| Symptom | What to check |
| --- | --- |
| A directory or `model_file` is reported under `audio` | Move the key above `[audio]`. |
| Invalid type or value | Use unquoted numbers. Integer settings reject decimals such as `128.0`. |
| Plain validation passes but playback validation fails | Use exact device names under 256 bytes. Avoid placeholders, `default`, `@` aliases, monitor sources, whitespace and control characters. |
| A model or Rig cannot be found | Check `fretty config paths`, then check the filename and the base directory used for that reference. |

# Amp controls

[Startup checks](../README.md#play-through-your-own-hardware) · [Knobs](#gate-and-eq) · [Chain](#chain) · [Pedals](#place-pedals-before-and-after-the-amp) · [Cabinet](#add-a-cabinet-to-a-standalone-nam) · [Save](#save-the-current-amp-sound-as-a-rig) · [Undo](#undo-and-redo)

On **Amp**, start at the top to choose a sound. Use the lower controls while playing. Try the layout with `make demo` for a silent session. Model loading needs a Tones-enabled session such as `fretty tui`.

| Area | What to look for |
|---|---|
| **SOUND** | Open **o Tones** to select a model. In a Rig Library session, **F11 Rigs** recalls a slot live during a rhythm or muted otherwise, **F12 Play** enables [F2–F4 quick recall](rig.md#rig-slots) and **i** opens Library muted. The model name stays visible during bypass. **Dry BYPASS** means you hear the dry signal when live. |
| **Tone Down** | With a NAM or Rig on Amp or Play, tap `j` to lower all strings by a half step, again for a full step and once more to turn it off. [Read the header and check the shortcut](pitch-shift.md#tone-down). |
| **RIG** | Follow the signal from left to right. Longer chains and parallel branches can use a list. Check on/off state, Mix and, when space allows, Gate and master EQ. With a Rig, use `e` to edit. |
| **LEVELS** | The arrow marks INPUT or OUTPUT. Tab switches between them. Adjust with ←/→ in 1 dB steps. PRE measures the incoming signal before software gain. Lower the interface gain if PRE clips. POST shows the final level. |
| **KEYS** | Check the available shortcuts on the right or below the levels. Press `?` for help. In My Tones, the bottom row tells you what Enter will do for the selected item. |

At 100×28 and above, Amp puts the signal path, controls and levels on the left and shortcuts on the right. PRE and POST stay in place when a take starts or a clip warning appears. At 80×24, Amp uses a single column. Compact layouts down to 38×10 prioritize mute status, warnings, meters and controls over section headings and extra hints.

Wide stage cards show their position first and the switch key in brackets. With multiple pedals the switch opens a picker. In Chain the selected card shows the field being adjusted. During recording, finish the take before changing the chain. Wide Play shows the rendered bar and beat during rhythm playback, with the count-in separate from bar one.

## Navigation

Press **Ctrl+K** on Amp or Play to find a command. Use ↑/↓ and Enter to open a result or Esc to cancel. Type `delay feed` to select Feedback directly when FX is available. Search also accepts ordered letters such as `chn` for Chain. Recently used commands come first on an empty query. FX fields show their current values. Search requires mute. Pressing **m** at the prompt stops recording. Once typing, **m**, **u** and **q** enter text.

Press **?** then **/** to look up a shortcut without running it. Both searches use the current key assignments. Try `pedal`, `cab`, `preset`, `help` and `F5` in the demo. Choosing **F5 → f Presets** in Ctrl+K opens the FX preset list. Help shows the keys to press after closing it.

- **Ctrl+F** opens My Tones search where available, like **o** then **/**. **Ctrl+S** opens the same Rig save dialog as **s**. Use **s** if the terminal intercepts Ctrl+S. Shift+S still opens Save As for a saved Rig.
- Search for `theme` or `density` and press Enter to cycle the current panel setting. For startup defaults set `FRETTY_THEME` to `default`, `contrast` (bright white on black) or `mono` (no colors). A nonempty `NO_COLOR` starts in mono. Set `FRETTY_DENSITY` to `auto`, `compact` (one column on Amp and Play) or `roomy` (use up to 135 content columns on larger terminals). These settings do not change Rig files.
- At 32 lines or taller, the two-column Amp view can show **CHANGES** for an edited Rig. It counts differences from the last load or save and lists up to three. A ● in a stage title marks an edited stage. The signal path shows Delay before or after the stages. With dry input, **GET STARTED** lists setup and sound selection steps.
- Wide **PRE** advice follows the current input. NO SIGNAL means zero input for this interval. MAX holds the peak until reset. Low is below −24 dBFS, OK extends to just below −6 dBFS, and Hot begins at −6 dBFS. These are meter ranges, not calibration targets. **CLIP** takes priority. Press **r** to clear peak history.

**Go to EQ** from Amp with a Rig by pressing F1, moving ↓ three times to **Edit: EQ** and pressing Enter once. Use ↑/↓ to browse, Esc to close or Enter to go. On a Rig the menu starts on the current panel. On a standalone input Amp it starts on **Tones**. On Amp and Play, `:` also opens Go to. Use the arrow keys and Enter to reach FX, Show, Rhythm, Rig slots, Play or Amp, and Practice when available. Home and End jump to the first and last entries. These routes work even if the terminal intercepts a function key. Editing or tuning stops recording. Tuner uses dry input and Library mutes audio.

**For Help**, press `?` to read the current panel’s keys. Use ←/→ to jump between categories while playing, or press `/` to find shortcuts by key or name, such as `shift+v`, `bass` or `gain ab`. Mute before typing. Muting stops recording. Esc leaves the search, then `?` or Esc closes Help.

Esc returns one level from Tuner to the previous panel or from Rig edit to Amp. Applied changes stay in effect. In Amp, Esc releases a knob selection or leaves **F12 Play** without ending the session. In standalone Compare, Esc quits. Use `q` to quit outside text entry. Amp asks before discarding unsaved edits. Library and Preview keep their own controls.

- **Help** outside search allows `m` to mute and `q` to quit. Close Help before pressing `u` to unmute. Ctrl+C exits immediately.
- **Rig edit** cycles through Rig → Gate → EQ → Master → Amp with `e`. Select a field with ↑/↓ or Tab, change it with ←/→ and select stages with `j` or `l`. When the list fits, the arrow marks the active field. Smaller views show its position and the total field count. Wide Rig and FX editors show **CURRENT** beside **BASELINE** when the loaded or saved settings still match the chain. Synced delay times use the current tempo in both columns.
- **Library** opens muted with `i`. Use `g` to stay live when already unmuted with live switching available. Press `m` before typing. Esc cancels search. At the discard prompt, `y` discards and `n` or Esc cancels.
- **Library Preview** reserves `y` to keep and `n` to revert. If either key normally controls Bypass, use `b` during Preview. Esc releases a selected Amp knob. Without a selection, Esc requests quit. Keep or revert before using F10 Rhythm or F12 Play.
- See [Playing and recording](playing.md) for level resets, Tuner, Rhythm, recording and Compare. See [My Tones](models.md) for loading sounds and comparing AI candidates.

### Display and shortcut preferences

Open **Ctrl+G** from Amp or Play, or search for Settings in **Ctrl+K**. Select with ↑/↓ and change with ←/→. Simple meters keep the peak, live bar and CLIP warning while omitting the extra current value and scale on wide screens. Sound shortcuts and Changes control the SOUND and CHANGES sections of the two-column Amp view. Recording and transport information stay visible.

To change a binding, mute first (**m** stops recording), select the action and press **Enter**. Tones, Pedal, Amp, Cab, Bypass, Tone Down and Mix default to **o p n c b j x**. Choose an unused key from that set or **f h l y ;**. To swap two bindings, move one to a free key first. Reserved keys and collisions are rejected. Mute, unmute and recording keys stay fixed. These mappings apply on Amp and Play. Text entry, other pages and confirmation prompts keep their own keys.

Press **s** to save the current display and bindings, **Esc** to cancel, or **0** then **s** to reset all preferences. During assignment, the first **Esc** cancels just that key. The local file is `$XDG_STATE_HOME/fretty/display.json` (default `~/.local/state/fretty/display.json`). Invalid settings open read-only. Move the file aside and restart to use defaults. Valid theme and density environment variables override saved values at startup, with nonempty `NO_COLOR` taking priority. Palette changes are temporary until saved through Settings.

## Precision and My Tones

- Select a numeric field on Amp, Chain, Mix, Rig edit or FX. Press `=` to see its range and current value. Mute before typing, enter a number without the unit and press Enter. Esc cancels. If the value is outside the range, use Backspace to correct it. Delay feedback accepts 0–95%. Integer fields reject fractions. Turn Sync off to edit Delay time directly.
- Hold Shift with the adjustment arrows for five steps while muted (50 ms on manual Delay Time). Ctrl with the same arrows uses the smallest step (for example 0.1 percentage points on Mix). Chain adjusts vertically. Ctrl+←/→ keeps its song navigation role whenever available.
- In [My Tones](models.md#find-a-sound), use `f` for favorites and `s` to cycle views.

## Amp GAIN

Press **2 GAIN** on Amp and adjust with ←/→ in 1 dB steps from −12 to +12 dB. Try +2 dB for more drive or −2 dB for a cleaner sound. The response depends on the capture. GAIN starts at 0 dB. Press `0` to reset it. When live, press twice within two seconds to reset a negative gain. Use ↑ or ↓ to return to INPUT or OUTPUT.

GAIN changes the signal entering the selected amp NAM. It leaves upstream pedals, the Gate detector, stage IN and automatic input calibration alone. With several amps, press `2` again to cycle through them. The number after GAIN identifies the stage. An unclassified NAM counts as an amp. The knob has no audible effect on a bypassed stage or at 0% Mix.

**Enter** toggles level trim while GAIN is selected. It starts off. When enabled, the ↕ marker appears and the wet signal gets half the opposite adjustment after the NAM. For example, +4 dB of GAIN applies −2 dB of trim. This can reduce volume changes, but loudness still depends on the model. Check POST and lower OUTPUT if needed.

## Gain A/B

Press `a` on Amp to switch gain pairs. In Rig edit, press Esc to return to Amp first. **Gain A/B** works with a NAM, a Rig or the silent demo. A saved Rig restores both INPUT/OUTPUT pairs and selects the one active at save time. Older Rigs without A/B data start on A with identical values in B. Brackets mark the active pair, for example `[A  +0 dB]  B  -6 dB`. The arrow marks the row you edit.

1. On Amp, press `a` if needed to select B. Press ↓ for OUTPUT and tap ← six times to lower B by 6 dB.
2. Press `2` and adjust GAIN for B. Press `a` again to compare with A. Each slot stores INPUT, OUTPUT and each amp's GAIN and level trim. Gate, EQ and Mix stay the same.
3. In `make demo`, press `u` to animate the silent meters. Compare POST while switching. Demo saves last for the session.

## Digital Delay, Compressor and Chorus

On Amp or Play with a Rig or standalone NAM, use **Alt+1** for Delay, **Alt+2** for Compressor and **Alt+3** for Chorus. Each key switches one effect on or off without interrupting recording. If a Compressor change raises effective Makeup by more than 1 dB while live, repeat Alt+2 within two seconds to confirm. **Shift+T** taps Delay time or the shared Rhythm tempo when synced. These shortcuts are inactive in full bypass or while editing a knob, stage or chain. Ctrl+Z undoes a switch or manual time change.

With a Rig or standalone NAM loaded, press **F5** from Amp to open Digital Delay. Press F5 again to cycle through Compressor, Chorus and back to Delay. Shift+F5 goes back one effect.

Press **Shift+B** from Amp, Play or an FX page to see the pedalboard. Use **1–3** or the arrow keys to pick a pedal, **Space** to switch it, **f** for presets while muted, **Enter** to edit or Esc to return to Amp or Play. Repeat Space within two seconds to confirm a live Makeup increase above 1 dB. The board is unavailable during recording or while saving a take.

In the FX editor, press **1** for Delay, **2** for Compressor or **3** for Chorus. Each effect remembers its selected row until you leave the editor. For example, switch from Delay Trails to Chorus Width and press **1** to return to Trails. The number keys still enter values and select preset slots in those dialogs.

Press **Space** on any row to toggle the selected effect without leaving the parameter. Entering the editor stops recording. Use ↑/↓ or Tab to select a field, ←/→ to change it and Esc to return to Amp. On the first row, → turns the effect on and ← turns it off. The three switches are independent and start off in older Rigs. Save as a Rig to recall the settings.

Amp shows DLY (Delay), CMP (Compressor) and CHO (Chorus) when space allows. A filled circle means on. The FX cards follow F5 order. The signal path below them shows processing order and follows Delay Position. Short screens use a status row. Numeric fields show sliders and larger screens add dials. While muted, press **0** to reset the selected numeric field to its default. Synced Time is read-only in the editor and shows the same tempo-derived value in Ctrl+K.

For faster FX edits, hold **Shift** with ←/→ while muted. Delay Time moves by 50 ms, so nine presses take it from 350 to 800 ms. Other numeric fields move by five regular steps. **Home** and **End** go to the minimum and maximum while muted. Modified arrows stop at the limits. Use **Alt+←/→** for the smallest step even while playing, such as 0.1 percentage points of Mix or 0.01 Hz of Chorus Rate. Integer fields move by one unit. Synced Delay Time stays locked.

| Effect | Controls | Try this |
|---|---|---|
| Digital Delay | Time 1–1500 ms, Feedback 0–95%, Mix 0–100%, Sync and Position | Start at 350 ms with 30% feedback and 25% mix. POST repeats the processed sound. PRE sends repeats through the stages together with the next note. |
| Compressor | Threshold −60 to 0 dB, Ratio 1:1 to 20:1, Attack 1–100 ms, Release 10–2000 ms, Smooth on/off, Makeup ±12 dB | Start at −18 dB and 4:1. Increase Attack to let more of the pick through. Check levels before raising Makeup, which drives the following stages harder. |
| Chorus | Rate 0.1–5 Hz, Depth, Mix and Width 0–100% | Start at 0.8 Hz, 40% depth and 30% mix. At 100% mix only the modulated signal remains. |

**Keep Dry** leaves the direct signal at full level and adds repeats at the selected Mix. Use it to keep playing through the first repeat, even at 100% Mix. The sum can be louder, so leave headroom and check POST. With Keep Dry off, raising Mix reduces the direct level as before.

**Trails** lets existing repeats decay when switching Delay off. New notes pass through without entering the delay. The outgoing setting controls the tail, including on A/B. Changing PRE/POST while enabled fades the old position out. Muting, full bypass and Tuner clear the tail. Both switches default to off.

Delay Sync offers quarter, dotted eighth (`1/8.`), eighth and sixteenth notes. Set the tempo in **F10 Rhythm** from Amp. The Time row shows the resulting delay even with the click stopped. At 120 BPM a dotted eighth lasts 375 ms. Turn Sync off to edit the stored millisecond value again. Rigs store the subdivision. DI reamp uses the saved Rhythm tempo for both tracks, defaulting to 120 BPM. Offline `rig compare` defaults to 120 BPM. Override both with 40–240 BPM, for example `fretty rig compare --bpm 90 --dry take.di.wav clean.toml` and `fretty tui --reamp take.di.wav clean.toml --bpm 90`. Put the reamp option last. Both show the tempo used. At 90 BPM a dotted eighth lasts 500 ms. Follow the [hardware checks](../README.md#play-through-your-own-hardware) before reamping. Loop playback keeps the DI length and cuts tails at the loop boundary.

The [Rig file](rig.md#optional-fx) holds one of each effect. Mute or full dry bypass clears pending echoes. The click and drums stay dry.

### FX A/B

Press **a** on an FX page to switch between two settings for that effect. The first switch copies A to B. Adjust B or recall another preset there, then press **a** to compare. Brackets mark the active side. Press **x** to copy the active settings to the other side without switching. Ctrl+Z and Ctrl+Y undo and redo these operations.

Delay, Compressor and Chorus have independent pairs. Switching preserves the other effects, [Gain A/B](#gain-ab), Rhythm tempo and mute state. While live, a switch that raises effective Compressor Makeup by more than 1 dB requires a second press of **a** within two seconds. A bypassed Compressor counts as 0 dB Makeup.

After recall, each side shows its preset name or User slot number. A trailing `*` means the active values differ from the referenced slot, including its on/off switch and any stored manual Delay time. Restore those values or overwrite that slot to clear the mark. Reopening the list refreshes User names and values. The header's **Unsaved** marker still compares the sound to the Rig.

The pairs are temporary. Rig saves include only the active setting of each effect. Loading a different sound starts a fresh comparison.

### FX graphs and differences

On an FX page press **w** to cycle through the graph, A/B differences and the normal editor. Esc returns directly to the editor. Use ↑↓ to select a field and ←→ to edit while watching the display. Larger layouts also show a preview alongside the editor when space permits.

The graphs preview the settings even when the effect is off. They use no audio samples.

- **Compressor** plots steady output against input in dB. The dotted line marks Threshold. Ratio changes the slope above it and Makeup shifts the curve. Watch [Gain reduction](#gain-reduction) for the actual response to playing, including Attack and Release.
- **Delay** shows up to eight echoes. Mix sets the first level and Feedback scales each successive echo. Levels below −60 dB disappear. The time axis follows Time or the synced subdivision at the current Rhythm tempo.
- **Chorus** shows how Rate and Depth vary the delay around 12 ms. The graph spans two seconds or one full cycle, whichever is longer. At Width 0% both channels use the original modulation. Raise Width to blend the second curve into the right channel. At 100% the delay times move in opposite directions. Try **Wide Chorus** for full width from a mono Rig. Set Depth and Mix above zero to hear the spread.

**FX A → B** lists only changed fields for this effect, including stored manual Delay time during Sync. The order stays A to B even when **a** switches the active side. Press **x** to copy the active settings to the other side and clear the differences.

### Tap Tempo

On Amp, Play or Digital Delay, tap **Shift+T** at least twice in quarter notes (40–240 BPM). The last four intervals are averaged. Pause for two seconds to start over. With Sync off, the interval sets Time in milliseconds and Ctrl+Z can undo the edit. With Sync on, tapping sets the shared [Rhythm tempo](playing.md#set-tempo-and-count-in), including any running click or drums. The subdivision and manual time stay intact. Tempo is outside Rig undo history. Tapping leaves stopped playback and disabled Delay off.

### Effect levels

While playing, an enabled effect shows **IN** and **OUT** peaks in dBFS in its editor. On the cards, read the two figures from left to right. Press **1**, **2** or **3** inside FX for the detailed meters. At narrow sizes the numbers take priority over the bars. **r** clears peaks.

The values cover the last meter interval (about 100 ms). Each is the largest absolute sample across both channels. They can come from different samples. Compressor OUT includes Makeup. Delay follows its selected PRE or POST position. Disabled effects and the outgoing Delay tail have no separate reading. Muting, dry bypass, tuning and the silent demo hide these meters. An internal peak above 0 dBFS can be attenuated later. Check POST for output clipping.

### Gain reduction

For a cleaner sustained bass note, select **Smooth** above Makeup and press →. It adds 2 ms smoothing to the gain reduction and may let more of a sharp attack through. Check POST and compare with ←. Smooth defaults to off and is saved with the Rig and Compressor presets.

On Compressor, **GAIN REDUCTION** shows the strongest attenuation before Makeup since the previous meter update. The bar fills at 24 dB and the number can go higher. A reading of 10 dB means the compressor removed 10 dB. Watch POST separately for the final level. The silent demo has dry meters only.

### FX presets

Each effect has six independent slots shared across Rigs. Delay rows show **Keep Dry** and **Trails** when enabled. Compressor rows show **Smooth** even when only the preset name fits. On narrow screens these labels take priority over feedback and mix. Use **d** to inspect all differences. Mute with **m**, press **f** on its FX page, then select a slot with **1–6** or ↑/↓.

- **n** saves the current effect with a name in an empty slot. On an occupied slot it edits only the name. Press Enter to save or Esc to cancel. Names accept up to 96 bytes of printable text. A blank name leaves the sound in the slot.
- **s** saves that effect, including its switch. For an occupied slot press **y** to replace the sound and keep its name or **Esc** to cancel.
- **Delete** then **y** removes just that effect and its name. Esc cancels. The current sound and other effects in the same slot stay intact.
- **Ctrl+Z** in the User list restores the latest deletion or overwrite for this effect, including its name. After overwriting, reopen the list with **f** first. The hint shows the target slot even when another row is selected. Restoring a preset leaves the current sound and its edit history alone.
- **d** shows changed values from **current → selected**. The list shows the same comparison when there is room. For synced Delay, Manual time is the value used when Sync is turned off. Use ↑/↓ to compare other slots or Esc to return to the list.
- **p** previews a User or Factory preset without writing a slot. Check the displayed settings, then press **u** to listen at low volume. **a** switches between the original and candidate and mutes each time. Press **u** again to listen. **Esc** restores the original and returns to the list. **Enter** keeps the preset as one undo step. Both leave output muted. Loss of focus or a window smaller than 38×10 cancels the trial. Demo shows the changes with dry meters only.
- **Enter** recalls that effect and stays muted. Delay presets use the current tempo for Sync. Check Makeup and levels before unmuting. Use Ctrl+Z to undo a recall, or save the Rig to keep the change with the sound.
- **Esc** closes the list. If another session saved a change, reopen it before trying again.

Press **←/→** to switch between User and Factory. The four read-only examples for each effect start enabled. To make a copy, recall one, adjust it, then press **f**, select an empty User slot and press **n**.

The User list keeps up to 16 restore steps per effect in memory. Renaming a slot or filling it again after deletion clears earlier steps for that slot. If another session has changed it, Undo will skip the conflicting restore. Use Undo before switching Rigs or leaving the session.

| Effect | 1 | 2 | 3 | 4 |
| --- | --- | --- | --- | --- |
| Digital Delay | Slapback | Rock Solo | Dotted Eighth | Ambient |
| Compressor | Clean Sustain | Funk Tight | Country Pick | Gentle Leveling |
| Chorus | Classic Clean | Wide Chorus | Subtle Shimmer | Deep Modulation |

User presets live in `$XDG_STATE_HOME/fretty/fx-presets.json` (default `~/.local/state/fretty/fx-presets.json`). Existing unnamed banks stay in version 1. Saving a name switches the bank to version 2, which older builds cannot open. Clearing the last name restores version 1. The silent demo keeps a separate bank in memory until exit.

## Gate and EQ

Each standalone NAM loads with Gate off and flat EQ. Gate acts before the model and the three EQ bands follow it. These settings last for the current sound. Loading a new capture resets them.

**Amp knobs** work with a standalone NAM, an active Rig and the silent demo. Press `1` for Gate threshold, `2` for [GAIN](#amp-gain) when an amp is loaded, `3` for Bass, `4` for Middle or `5` for Treble. The arrow marks the selected knob. Use ←/→ for 1 dB steps. Press Enter with Gate selected to toggle it. Adjusting the threshold while Gate is off leaves it off. Press `0` to reset the threshold to −55 dB or the selected EQ band to 0 dB. Press ↑ for INPUT or ↓ for OUTPUT to resume gain adjustment. Changes take effect immediately. Global bypass hides the knobs and preserves their settings.

### Adjust the noise gate

On a Rig, press `e` until you reach Gate. Set Threshold just above the idle noise and check that quiet notes still open the gate. The detector follows the signal after INPUT gain. It starts counting Hold once the level drops 5 dB below Threshold.

A closed gate ignores isolated one-sample spikes. Within three samples, one must reach Threshold and a second must reach the closing level. This can delay opening by up to two samples (42 µs at 48 kHz) for a qualifying pick. Very short isolated sounds may stay attenuated. The gate cannot remove hum while you play.

- If low notes break up with a short Hold, try 3–5 ms first. Increase it further if necessary. Changing Hold uses the time already spent below the closing level.
- Increase Release for a longer fade after Hold. Shorten it for tighter stops.
- Range sets the final attenuation. Try a smaller value if complete silence sounds abrupt. At 0 dB the signal passes unchanged while detection continues. Live Range changes blend over 5 ms.

## Check the input and cabinet

Look next to **MODEL** or open **? Help** on Amp and press **End** for the full status. Global dry bypass hides these details.

- **IN 1** describes the first serial NAM. **Auto +0.00 dB** means the device and NAM references agree. **Manual** shows the stage IN overriding auto trim. **Calibrated** shows explicit Rig input correction, which can coexist with manual gain.
- **No NAM ref** or **No device ref** identifies missing calibration data. Only set `audio.auto_nam_dbu` from a measurement at the current hardware gain. **Over +12 dB limit** means automatic trim was skipped because the positive input and output corrections together would exceed the boost limit.
- **Double Cab** means at least two active cabinet stages share a path. Check the NAM role before adding an IR. **NAM cab?** or **NAM cab unknown** means the capture's cabinet status is unconfirmed. **Mixed** indicates some dry signal remains. Use the [offline sound check](rig.md#offline-sound-check) to look for phase cancellation.

## Mix

**x Mix** on the standard Amp screen and in the demo replaces the knob strip with the loaded pedal, amp and Cab IR stages. Each stage has its own IN gain, OUT gain and wet MIX. The main INPUT and OUTPUT gains stay independent. Turn off global bypass first.

- Choose a row with ↑/↓ and a column with Tab or Shift+Tab. Adjust with ←/→ in 1 dB steps (−60 to +12 dB) or 1 percentage point (0–100%). Press `0` to reset the selected gain to 0 dB or MIX to 100%. In Mix and Chain, resetting a negative live IN or OUT gain requires a second press within two seconds. Another key cancels the confirmation.
- Changes apply immediately. At 0% MIX the stage passes dry audio through its OUT gain. Bypassing the stage skips that gain too. You can edit a bypassed stage before turning it back on.
- Press `s` to save the Rig or Shift+S to save a copy directly from the table. Press `x`, Enter or Esc to return to the knobs. This keeps your edits in the current session.

## Stage switches

In the [two-column Amp view](images/amp-demo.png), **01 PEDAL [6]** means the first stage in the chain responds to key `6`. Moving the pedal changes its position number. The switch key follows the stage type.

**Stage switches** on the standard Amp screen and in the demo work independently. Press `6` for a pedal NAM, `7` for an amp NAM or `8` for a Cab IR. Only loaded stages appear. Press again to restore a bypassed stage. Live switches crossfade over 5 ms. Start at low volume because the two settings can differ in level. When several stages share a key, the screen shows the number enabled (for example, `1/2`). Choose a stage with ↑/↓ and press Enter to toggle it or Esc to cancel.

A stage marked **OFF** stays loaded and keeps its settings. Use **s** to save the individual switches with the Rig or **Shift+S** to save a copy. Global dry bypass (`b`) is temporary. Turn it off to use the stage switches again.

## Chain

**Enter Chain** from INPUT or OUTPUT selects the first loaded stage. From a knob, press ↑ first. The highlighted card and the marked row identify the same stage. This works on Amp, including `make demo` and `make demo-guitar`.

| In Chain | Action |
|---|---|
| ← / → | Select a pedal, amp or Cab IR in signal order. |
| Space | Toggle only that stage. |
| Tab / Shift+Tab | Select IN, OUT or MIX. Use ↑/↓ to adjust and `0` to reset. |
| Enter | Pick a replacement for the selected stage. |
| Delete then `y` | Remove the stage from the chain. Esc cancels. Files stay on disk. |
| `[` / `]` | Move a pedal earlier or later, including across the amp. |
| Esc | Return to the main controls. |

Topology changes restart muted. Stop recording first. Replacing a standalone amp keeps its settings in an unsaved Rig. Removing the only amp keeps the remaining stages in order. Press `n` to add an amp after the leading pedals. Removing the final stage returns to dry input. Save edits with `s` or Shift+S. Outside Chain and the pedal picker, `[` and `]` still adjust the metronome.

## Edit and save a loaded Rig

These controls apply to ordinary Amp sessions. In `--library`, use the [Library draft editor](rig.md#build-a-rig).

On Amp after loading a Rig with **o Tones** or `--rig`, adjust Gate, GAIN and EQ with `1`–`5` and ←/→. Press Enter on Gate to toggle it. Use ↑/↓ to return to input/output gain. Stop recording and wait for saving to finish before changing stages or saving a Rig.

- **n Amp** replaces just the amp NAM. Choose a capture from `model_dir` or **Open local .nam…**. The list includes all usable NAMs. Use Tab to select the target if the Rig has multiple amp stages. Unclassified NAMs are eligible too. Press Enter to apply muted or Esc to cancel. The pedal, Cab IR, Gate, EQ, gains and stage settings stay in place. Check whether the new capture already includes a cabinet and check levels before unmuting. Use **o Tones** to switch the entire sound.
- **c Cab IR** opens the WAV list. If the Rig has multiple cabinets, Tab selects the target stage. Choose a WAV to replace it or **Remove Cab IR** to remove that stage. Press Enter to apply muted. Other stages and current knob settings are kept. The Rig file stays unchanged until you save.
- **s Save** mutes and shows the loaded file. Press **y** to replace it, **a** for Save As or Esc to cancel. The file is rewritten from the Rig settings, so comments and formatting are lost. A changed, missing or symlinked file cannot be overwritten.
- **Shift+S Save As** creates a new file under the same rules as a standalone NAM save. After saving, the new copy becomes the active Rig and subsequent overwrites target it.

### Place pedals before and after the amp

On Amp with a standalone NAM or a saved Rig, press **p Pedal**. Choose a pedal capture from `model_dir` or **Open local .nam…**. The list shows all usable NAMs. Use `a` to inspect a capture, `/` to search or F5 to rescan. Mute before typing. Stop recording and wait for the save to finish before applying a change.

- Choose **1 PRE** to append a pedal before the first amp or **2 POST** to append one after it. Select a NAM and press Enter. With no pedals, Enter defaults to PRE. With pedals loaded, `+` also opens PRE addition. The limit is eight stages including the amp and Cab IR.
- The usual order is **PRE pedals → Amp → POST pedals → Cab IR**. An unclassified NAM counts as an amp. POST includes consecutive pedal NAMs immediately after the first amp on its branch and stops before a cabinet or other stage.
- To replace, press **p**, use Tab to target a pedal, choose a NAM and press Enter. To move it, use `[` toward the input or `]` toward the output. Each key swaps it with the neighboring pedal or the adjacent amp and restarts muted. A pedal keeps its settings and cannot cross branches.
- Use **6** to toggle individual pedals. In **x Mix**, select a stage with ↑/↓, cycle through IN, OUT and MIX with Tab and adjust with ←/→.
- To remove the selected pedal, choose **Remove Pedal NAM** with End and press Enter. Esc cancels. Changes preserve the cabinet, Gate, EQ and gains and restart muted. Check silence and levels before unmuting.
- Adding a pedal to a standalone NAM creates an unsaved Rig. Keep any local trial capture in My Tones first if you want a managed copy. All referenced files must remain available. Press **s** to name the Rig. For a saved Rig, use **s** → **y** to overwrite or **Shift+S** to save a copy.

### Add a cabinet to a standalone NAM

In a standard `fretty tui` session, load a NAM with **o Tones** or start with `--model`. Check whether the capture already includes a cabinet before adding another. Amp starts without an IR.

1. Press **c Cab IR** on Amp. Select a WAV from `ir_dir` with ↑/↓ or choose **Open local .wav…** to enter an absolute path or a path relative to the working directory. Use `/` to search, `a` for details and F5 to rescan. Mute before typing.
2. Stop recording and wait for saving to finish. Press Enter to load or replace the cabinet. Amp mutes and prepares the NAM → Cab IR chain. Esc cancels preparation. Check silence and PRE at low volume before unmuting.
3. To return to the NAM alone, press `c`, choose **Remove Cab IR** and press Enter. Changes keep the loaded NAM, gain targets, Gate, EQ, bypass and tempo. Choosing another NAM or dry input clears the cabinet. No config is written.

Cab IRs must be 48 kHz mono or stereo WAVs (PCM16, PCM24 or float32), up to 4096 samples per channel and 1 MiB. The chooser uses the same session restrictions as Tones.

## Save the current Amp sound as a Rig

From a standalone NAM on Amp, press **s Save Rig**. This mutes the session. Check the chain, knobs and destination, type a new name and press Enter. Esc cancels before confirmation. Finish recording and wait for any recording save first.

- FretTTY writes a new file in `rig_dir` or the working directory if unset. The directory must exist. Choose `.toml` or `.json` (default). Save As refuses existing filenames.
- The Rig keeps the amp NAM, ordered pedal NAMs and optional Cab IR, each stage’s IN, OUT, MIX and bypass state, Gate, FX, master EQ and both gain memories with the active selection. Global bypass and mute are temporary. The app stores rhythm settings separately from Rigs. The NAM role stays unknown because a standalone capture may already include a cabinet.
- Keep the original assets in place. The Rig stores relative references and SHA256 hashes. Saving fails if a loaded file changed. Saving leaves the current session muted and does not switch models.

Check the file offline with `fretty rig check --file /path/to/name.json`. See [Rigs and the library](rig.md) for editing and recall.

When saving an edited Rig, **CHANGES** compares the current sound with the last load or successful save. It lists the active gain pair and each pair’s edits separately. Stage numbers refer to positions in the chain. Use ↑/↓ or PgUp/PgDn to scroll through changes while keeping the destination and save controls visible.

## Undo and redo

On **Amp**, **FX** and **Rig edit**, use **Ctrl+Z** to undo and **Ctrl+Y** to redo up to 64 edits to gains, A/B selection, Gate, FX, EQ, stage levels, mix and stage bypass. A held arrow counts as one edit when the terminal reports repeats. If restoring an input, output, compressor makeup or stage gain would raise it by more than 1 dB while unmuted, press the same shortcut again within two seconds to confirm.

Saving keeps the history. A new edit clears redo. Loading another sound, changing the chain, switching AI candidates or changing gain or stage bypass via MIDI clears the history. Library drafts have separate undo and redo.

## Compare the whole tone

On **Amp**, press **z** with unsaved edits to compare the whole tone. **A** is the last loaded or saved sound. **B** is your current edit. The lowercase **a** shortcut on Amp still switches only the gain pair.

- **z** opens on A and switches between A and B. Each switch mutes playback and stops the rhythm. Check levels before pressing **u** to listen. **m** mutes. Use ↑/↓ or PgUp/PgDn to review the changes from A to B.
- **Esc** or **q** returns to B muted instead of quitting. Editing, saving and recording are disabled during comparison. Your edits and undo history survive the comparison.
- Stop recording and wait for the write to finish before comparing. Turn off global bypass first. A different signal chain requires a muted stream restart. If preparation fails, your edited sound stays available.

## Unsaved edits

**Unsaved** in the Amp or Rig edit header means the sound differs from the last load or successful save. This includes both gain pairs, the A/B selection, Gate, FX, EQ, stage settings and the signal chain. Restoring those values clears the marker. Mute, global bypass and peak reset leave it unchanged. The silent demo tracks changes for the current session only.

If you release a momentary MIDI effect during a save, the file keeps the settings you confirmed. **Rig saved · newer edits unsaved** means the live sound has changed since then. Any pending quit or load stops so you can review the change and save again.

With **Unsaved** edits, quitting, loading a full tone, removing the last stage or switching to an AI candidate that replaces edits opens a muted confirmation. Individual stage replacements keep the edit session. Library drafts have their own confirmation.

- **s Save** opens the usual save dialog. The requested action continues only after a successful save. Canceling the save, losing focus or shrinking below 38×10 cancels the pending action. An already confirmed write can still finish.
- **d Discard** continues without saving. **Esc** cancels and keeps your edits muted. Press **u** on Amp when ready to play again.
- **Ctrl+C** exits immediately without asking. Demo saves last only until exit, so the demo quit prompt offers discard and cancel.

## Resume after an interruption

Amp shows why playback muted when space allows. After a focus or window-size interruption, check **Focus lost** or **Window too small**. Loading a tone or opening Save mutes playback. Success messages marked ✓ disappear after four seconds. Press Esc to dismiss errors marked ×. Use `r` to clear held peaks and clip warnings. If a load fails and the previous tone is restored, it stays muted. Press **u** when ready to resume.

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func comparisonSine(ch, frames int) []byte {
	w := make([]byte, 44+2*ch*frames)
	copy(w, "RIFF")
	copy(w[8:], "WAVEfmt ")
	copy(w[36:], "data")
	for i, v := range map[int]int{4: len(w) - 8, 16: 16, 24: 48000, 28: 96000 * ch, 40: len(w) - 44} {
		binary.LittleEndian.PutUint32(w[i:], uint32(v))
	}
	for i, v := range map[int]int{20: 1, 22: ch, 32: ch * 2, 34: 16} {
		binary.LittleEndian.PutUint16(w[i:], uint16(v))
	}
	for i := range frames {
		binary.LittleEndian.PutUint16(w[44+2*i:], uint16(int16(3276.8*math.Sin(2*math.Pi*1000*float64(i)/48000))))
	}
	return w
}

func TestRigCompare(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CONFIG_DIRS", dir)
	write := func(name string, b []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("amp.nam", []byte(`{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":1,"bias":false},"weights":[1],"metadata":{"input_level_dbu":0}}`))
	rig := func(db int) string {
		return write(fmt.Sprintf("%d.json", db), []byte(fmt.Sprintf(`{"schema_version":1,"name":"test","input_db":0,"output_db":%d,"blocks":[{"kind":"nam","id":"amp","file":"amp.nam","mix":1}]}`, db)))
	}
	a, b := rig(0), rig(-6)
	wave := func(ch int) string {
		return write(fmt.Sprintf("dry%d.wav", ch), comparisonSine(ch, 48000))
	}
	dry := wave(1)
	var out bytes.Buffer
	if code := run([]string{"rig", "compare", "--bpm", "90", "--dry", dry, "--oversample", "1", a, b}, &out, &out); code != 0 {
		t.Fatal(code, out.String())
	}
	t.Log(out.String())
	if !strings.Contains(out.String(), "90 BPM") || !strings.Contains(out.String(), "dry WAV") || !strings.Contains(out.String(), "-20.00") || !strings.Contains(out.String(), "-26.00") || !strings.Contains(out.String(), "-6.00") || strings.Count(out.String(), "1x") != 2 {
		t.Fatal(out.String())
	}
	out.Reset()
	if code := run([]string{"rig", "compare", a}, &out, &out); code != 0 || !strings.Contains(out.String(), "extended riff") || !strings.Contains(out.String(), "4x") {
		t.Fatal(code, out.String())
	}
	t.Log(out.String())
	t.Run("configured input calibration", func(t *testing.T) {
		if err := os.Mkdir(filepath.Join(dir, "fretty"), 0700); err != nil {
			t.Fatal(err)
		}
		write("fretty/config.toml", []byte("schema_version=1\n[audio]\ninput_device='in'\noutput_device='out'\nauto_nam_dbu=-6\n"))
		var calibrated bytes.Buffer
		if code := run([]string{"rig", "compare", "--dry", dry, "--oversample", "1", a}, &calibrated, &calibrated); code != 0 || !strings.Contains(calibrated.String(), "-26.00") || strings.Contains(calibrated.String(), "-20.00") {
			t.Fatal(code, calibrated.String())
		}
	})
	for _, args := range [][]string{{"--bpm", "39", a}, {"--bpm", "241", a}, {}, {"--dry", "", a}, {"--dry", dry, "--dry", dry, a}, {"--dry", wave(2), a}, {"--dry", a, a}, {"--oversample", "auto", a}, {"--full-scale-dbu", "NaN", a}, {a, "missing"}} {
		out.Reset()
		if run(append([]string{"rig", "compare"}, args...), &out, io.Discard) == 0 || out.Len() != 0 {
			t.Fatal(args, out.String())
		}
	}
}

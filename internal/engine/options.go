package engine

import (
	"errors"
	"slices"
	"strconv"
)

// Fields is the complete set of per-test options exposed to the browser.
// Only these names may become CLI arguments. Values use GoECS's wire strings.
type Field struct {
	Key     string
	Default string
	Choices []string `json:",omitempty"`
	Max     int      `json:",omitempty"`
}

func choice(key string, values ...string) Field {
	return Field{Key: key, Default: values[0], Choices: values}
}

var Fields = map[string][]Field{
	"cpu":    {choice("cpu-method", "sysbench", "geekbench"), choice("cpu-thread", "multi", "single")},
	"memory": {choice("memory-method", "stream", "sysbench", "dd", "auto")},
	"disk":   {choice("disk-method", "fio", "dd"), choice("diskmc", "false", "true")},
	"ping":   {choice("ping-scope", "china", "international"), choice("ping-sort", "latency", "name")},
	"tcp":    {choice("tcp-format", "compact", "full"), choice("tcp-sort", "name", "latency")},
	"nt3":    {choice("nt3-location", "GZ", "SH", "BJ", "CD", "ALL"), choice("nt3-type", "ipv4", "ipv6", "both")},
	"speed":  {{Key: "spnum", Default: "2"}},
	"ut": {
		choice("utregion", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "21", "22"),
		choice("utipver", "auto", "ipv4", "ipv6"),
		{Key: "ut-concurrency", Default: "20", Max: 100},
	},
}

func (f Field) valid(s string) bool {
	if f.Choices != nil {
		return slices.Contains(f.Choices, s)
	}
	// Canonical positive integers, exactly representable by the web editor.
	n, err := strconv.ParseUint(s, 10, 53)
	return err == nil && n > 0 && (f.Max == 0 || n <= uint64(f.Max)) && strconv.FormatUint(n, 10) == s
}

type Params map[string]string
type Options map[string]Params

type Test struct {
	Key    string
	Params Params
}

var ErrParams = errors.New("invalid_params")

// Snapshot resolves each selected field independently. A saved plan takes
// precedence over current defaults, including when a legacy client edits it.
// A fresh map at each level keeps active runs, undo and saved plans isolated.
func (input Options) Snapshot(items []string, previous, defaults Options) (Options, error) {
	for k, params := range input {
		if !slices.Contains(items, k) || len(Fields[k]) == 0 || params == nil {
			return nil, ErrParams
		}
	}
	out := Options{}
	for _, k := range items {
		if len(Fields[k]) == 0 {
			continue
		}
		values := Params{}
		supplied := 0
		for _, field := range Fields[k] {
			v, ok := input[k][field.Key]
			if ok {
				supplied++
			} else if v, ok = previous[k][field.Key]; !ok {
				if v, ok = defaults[k][field.Key]; !ok {
					v = field.Default
				}
			}
			if !field.valid(v) {
				return nil, ErrParams
			}
			values[field.Key] = v
		}
		if supplied != len(input[k]) {
			return nil, ErrParams
		}
		out[k] = values
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (input Options) ResolveDefaults(previous Options) (Options, error) {
	return input.Snapshot(modules, previous, nil)
}

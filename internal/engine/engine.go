package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

var modules = strings.Fields("basic cpu memory disk ping tcp backtrace nt3 speed security ut email web tgdc")
var aliases = map[string]string{"basic": "basics", "ut": "media", "nt3": "routes"}

// ValidModule reports whether key names a supported GoECS test.
func ValidModule(key string) bool {
	return slices.Contains(modules, key)
}

// Runner uses the settings captured when a run starts.
type Runner struct {
	Binary   string
	Language string
	Upload   bool
	Params   Params
	// Called with the next retry number while waiting and again at launch.
	OnRetry func(number int, waiting bool)
}

func (r Runner) flags(key string) []string {
	lang := r.Language
	// English GoECS overrides China Ping and disables China routes.
	if key == "ping" || key == "nt3" || key == "backtrace" {
		lang = "zh"
	}
	args := []string{"-menu=false", "-lang=" + lang, "-upload=" + strconv.FormatBool(r.Upload), "-json=report.json", "-analysis=true"}
	for _, k := range modules {
		args = append(args, fmt.Sprintf("-%s=%t", k, key == k))
	}
	for _, field := range Fields[key] {
		if v, ok := r.Params[field.Key]; !field.Statistics && ok && field.valid(v) {
			args = append(args, "-"+field.Key+"="+v)
		}
	}
	return args
}

// The first occurrence keeps the legacy path. Later variants have their own
// reports, logs and temporary files, even when two schedules start together.
func StepDir(key string, variant int) string {
	if variant > 1 {
		return key + "-" + strconv.Itoa(variant)
	}
	return key
}

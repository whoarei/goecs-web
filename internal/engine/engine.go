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
}

func (r Runner) flags(key string) []string {
	lang := r.Language
	// English GoECS switches Ping to international nodes and disables China routes.
	if key == "ping" || key == "nt3" || key == "backtrace" {
		lang = "zh"
	}
	args := []string{"-menu=false", "-lang=" + lang, "-upload=" + strconv.FormatBool(r.Upload), "-json=report.json", "-analysis=true"}
	for _, k := range modules {
		args = append(args, fmt.Sprintf("-%s=%t", k, key == k))
	}
	return args
}

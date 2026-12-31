package web

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"goecs-web/internal/engine"
)

var variable = regexp.MustCompile(`\{\{[a-zA-Z][a-zA-Z0-9]*\}\}`)

// Keep this check in the normal Go build/test workflow, including Docker.
// The catalogs have two levels: a feature and a message ID.
func catalog(t *testing.T, file string) map[string]string {
	t.Helper()
	b, err := assets.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var groups map[string]map[string]string
	if err := json.Unmarshal(b, &groups); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	messages := map[string]string{}
	for group, entries := range groups {
		for name, text := range entries {
			key := group + "." + name
			// Some messages are also used in generated HTML attributes.
			if strings.TrimSpace(text) == "" || strings.ContainsAny(variable.ReplaceAllString(text, ""), `{}<>"`) {
				t.Errorf("%s %s: expected plain text with valid placeholders, got %q", file, key, text)
			}
			vars := variable.FindAllString(text, -1)
			slices.Sort(vars)
			messages[key] = strings.Join(vars, " ")
			if strings.HasSuffix(key, "_other") && !slices.Contains(vars, "{{count}}") {
				t.Errorf("%s %s: plural message needs {{count}}", file, key)
			}
		}
	}
	return messages
}

func TestTranslationCatalogs(t *testing.T) {
	base := catalog(t, "locales/zh-CN.json")
	files, err := fs.Glob(assets, "locales/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			got := catalog(t, file)
			for key, want := range base {
				forms := []string{key}
				if file == "locales/en.json" && strings.HasSuffix(key, "_other") {
					forms = append(forms, strings.TrimSuffix(key, "_other")+"_one")
				}
				for _, form := range forms {
					if vars, ok := got[form]; !ok {
						t.Errorf("missing %s", form)
					} else if vars != want {
						t.Errorf("%s placeholders: got %q, want %q", form, vars, want)
					}
					delete(got, form)
				}
			}
			for key := range got {
				t.Errorf("unexpected key %s", key)
			}
		})
	}
}

func TestTranslationReferences(t *testing.T) {
	base := catalog(t, "locales/zh-CN.json")
	check := func(file, key string) {
		if _, ok := base[key]; !ok {
			if _, ok := base[key+"_other"]; !ok {
				t.Errorf("%s references unknown translation %q", file, key)
			}
		}
	}
	for _, m := range regexp.MustCompile(`data-i18n="([^"]+)"`).FindAllSubmatch(index, -1) {
		check("index.html", string(m[1]))
	}
	for lang, messages := range loginMessages {
		for _, key := range strings.Fields("language auto username password title remember submit show hide invalid failed") {
			if messages[key] == "" {
				t.Errorf("login missing %s for %s", key, lang)
			}
		}
	}
	files, err := fs.Glob(assets, "js/*.js")
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`\bt\(\s*['"]([\w-]+\.[\w-]+)['"]`)
	for _, file := range files {
		js, err := assets.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllSubmatch(js, -1) {
			check(file, string(m[1]))
		}
	}
	// Dynamic references use the engine's wire keys, not translated labels.
	for group, keys := range map[string]string{
		"ls":     "issued downloaded queued waiting running done partial stopped ready lastTest codeExpired invalidPlan invalidInterval invalidStart shortWindow invalidName deviceLimit unsupported",
		"test":   "basic backtrace security email web tgdc",
		"status": "ok running partial skipped waiting error timeout unavailable interrupted canceled",
		"reason": "step_timeout invalid_report missing_result network_unavailable dns_unavailable dns_unreachable",
		"error":  "request invalid_run invalid_settings invalid_params invalid_plan invalid_time_zone plan_changed run_in_progress start_failed save_failed login_required forbidden post_required",
		"region": "tw hk jp kr na sa eu af oc",
	} {
		for key := range strings.FieldsSeq(keys) {
			check("dynamic labels", group+"."+key)
		}
	}
	for test, fields := range engine.Fields {
		check("engine.Fields", "test."+test)
		for _, field := range fields {
			check("engine.Fields", "field."+field.Key)
			if field.Key == "utregion" {
				continue // rendered as a combination of region and scope
			}
			for _, value := range field.Choices {
				if field.Statistics {
					check("statistics", "bandwidth."+value)
					continue
				}
				switch value {
				case "sysbench", "fio", "dd", "stream", "geekbench", "ipv4", "ipv6":
					continue // fixed product and protocol names
				}
				check("engine.Fields", "choice."+value)
			}
		}
	}
}

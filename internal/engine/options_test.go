package engine

import (
	"maps"
	"slices"
	"testing"
)

func TestParameterDefaultsAndFlags(t *testing.T) {
	want := Options{
		"cpu":    {"cpu-method": "sysbench", "cpu-thread": "multi"},
		"memory": {"memory-method": "stream"},
		"disk":   {"disk-method": "fio", "diskmc": "false"},
		"ping":   {"ping-scope": "china", "ping-sort": "latency"},
		"tcp":    {"tcp-format": "compact", "tcp-sort": "name"},
		"nt3":    {"nt3-location": "GZ", "nt3-type": "ipv4"},
		"speed":  {"spnum": "2", "dimensions": "all", "metrics": "median"},
		"ut":     {"utregion": "0", "utipver": "auto", "ut-concurrency": "20"},
	}
	defaults, err := Options(nil).ResolveDefaults(nil)
	if err != nil || len(defaults) != len(want) {
		t.Fatal(err, defaults)
	}
	for key, params := range want {
		if !maps.Equal(params, defaults[key]) {
			t.Fatal(key, defaults[key])
		}
	}
	custom := Options{
		"cpu":    {"cpu-method": "geekbench", "cpu-thread": "single"},
		"memory": {"memory-method": "dd"},
		"disk":   {"disk-method": "dd", "diskmc": "true"},
		"ping":   {"ping-scope": "international", "ping-sort": "name"},
		"tcp":    {"tcp-format": "full", "tcp-sort": "latency"},
		"nt3":    {"nt3-location": "ALL", "nt3-type": "both"},
		"speed":  {"spnum": "5"},
		"ut":     {"utregion": "22", "utipver": "ipv6", "ut-concurrency": "100"},
	}
	resolved, err := custom.ResolveDefaults(defaults)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range modules {
		r := Runner{Language: "en", Params: resolved[key]}
		flags := r.flags(key)
		for k, values := range custom {
			for field, value := range values {
				if slices.Contains(flags, "-"+field+"="+value) != (k == key) {
					t.Fatalf("%s %s %v", key, field, flags)
				}
			}
		}
	}
}

func TestParameterValidation(t *testing.T) {
	for _, bad := range []Options{
		{"cpu": {"cpu-thread": "8"}}, {"disk": {"diskp": "/tmp"}}, {"disk": {"diskmc": "1"}},
		{"ping": {"ping-sort": "-upload=true"}}, {"ping": {"ping-scope": "auto"}},
		{"nt3": {"nt3-location": "SZ"}}, {"backtrace": {}}, {"unknown": {}}, {"tcp": nil},
		{"ut": {"utipver": "both"}}, {"ut": {"utregion": "23"}}, {"ut": {"ut-concurrency": "101"}},
		{"speed": {"spnum": "0"}}, {"speed": {"spnum": "-1"}}, {"speed": {"spnum": "2.5"}},
		{"speed": {"spnum": "01"}}, {"speed": {"spnum": "9007199254740992"}},
		{"speed": {"dimensions": ""}}, {"speed": {"metrics": "median,median"}},
		{"speed": {"dimensions": "telecom,unknown"}}, {"speed": {"metrics": "max,"}},
		{"speed": {"metrics": "min,-upload=true"}}, {"speed": {"dimensions": "mean"}},
	} {
		if _, err := bad.ResolveDefaults(nil); err != ErrParams {
			t.Fatal("accepted", bad)
		}
	}
}

func TestStatisticsAreNotMeasurementFlags(t *testing.T) {
	options, err := Options{"speed": {"dimensions": "nearby,unicom,telecom", "metrics": "min,max,median"}}.ResolveDefaults(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := options["speed"]
	if p["dimensions"] != "telecom,unicom,nearby" || p["metrics"] != "median,max,min" {
		t.Fatal(p)
	}
	a, b := Runner{Params: p}, Runner{Params: Params{"spnum": "2"}}
	if !slices.Equal(a.flags("speed"), b.flags("speed")) {
		t.Fatal(a.flags("speed"))
	}
}

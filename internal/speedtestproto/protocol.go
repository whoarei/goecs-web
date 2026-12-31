// Package speedtestproto is the contract between the GoECS test gateway,
// the embedded browser and the first-party command line client.
package speedtestproto

import "time"

const Algorithm = "ls-1.1.6-v2"

type Plan struct {
	StartAt         *time.Time `json:",omitempty"`
	Count           int
	IntervalSeconds int
	DownloadSeconds int
	UploadSeconds   int
	Network         string `json:",omitempty"` // local interface name or source address
}

// The JSON keys are the actual LibreSpeed Worker setting names. Do not
// send executable code, URLs or filesystem paths in a measurement profile.
type Profile struct {
	Download       int     `json:"time_dl_max"`
	Upload         int     `json:"time_ul_max"`
	DownWarmup     float64 `json:"time_dlGraceTime"`
	UpWarmup       float64 `json:"time_ulGraceTime"`
	Auto           bool    `json:"time_auto"`
	Pings          int     `json:"count_ping"`
	StreamsDown    int     `json:"xhr_dlMultistream"`
	StreamsUp      int     `json:"xhr_ulMultistream"`
	StaggerMS      int     `json:"xhr_multistreamDelay"`
	DownloadMiB    int     `json:"garbagePhp_chunkSize"`
	UploadMiB      int     `json:"xhr_ul_blob_megabytes"`
	Factor         float64 `json:"overheadCompensationFactor"`
	PerformanceAPI bool    `json:"ping_allowPerformanceApi"`
}

func Settings(download, upload int) Profile {
	return Profile{Download: download, Upload: upload, DownWarmup: 1.2, UpWarmup: 1.5,
		Auto: true, Pings: 8, StreamsDown: 3, StreamsUp: 2, StaggerMS: 300,
		DownloadMiB: 8, UploadMiB: 2, Factor: 1, PerformanceAPI: false}
}

func (p Profile) Valid() bool {
	return p.Download >= 3 && p.Download <= 15 && p.Upload >= 3 && p.Upload <= 15 &&
		p == Settings(p.Download, p.Upload)
}

type Region struct{ Country, Province, City, ISP string }
type Metrics struct{ Download, Upload, Ping, Jitter float64 }

// A 202 response is a wait instruction, never a transfer grant. Waiting
// uses a separate credential and consumes no measurement session time.
type Reply struct {
	Region
	State     string
	Algorithm string   `json:",omitempty"`
	Profile   *Profile `json:",omitempty"`
	Position  int      `json:",omitempty"`
	WaitMS    int      `json:",omitempty"`
	Ticket    string   `json:",omitempty"`
	Attempt   int      `json:",omitempty"`
}
type Enrollment struct {
	Progress
	Key  string
	Plan Plan
}

// Progress is a read-only snapshot for the enrolled device. Now lets it
// schedule the next attempt locally even if its wall clock differs.
type Progress struct {
	ID, Name, State    string
	Started, Completed int
	Bytes              int64
	Exit               Region
	Now                time.Time
	NextAt             *time.Time `json:",omitempty"`
	ExpiresAt          *time.Time `json:",omitempty"`
	Last               *Reading   `json:",omitempty"`
}

type Reading struct {
	At      time.Time
	Attempt int
	Region
	Metrics
}

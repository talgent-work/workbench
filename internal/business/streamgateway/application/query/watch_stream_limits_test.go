package query

import (
	"testing"
	"time"
)

// A zero bound takes its default; a negative one is refused at start.
func TestWatchStreamOptionsRefuseANegativeBound(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options WatchStreamOptions
		wantErr bool
	}{
		{name: "zero takes the defaults", options: WatchStreamOptions{}},
		{name: "configured", options: WatchStreamOptions{MaxStreams: 5000, MaxStreamsPerReader: 64, OpensPerSecond: 50, OpenBurst: 200, HeartbeatInterval: 30 * time.Second, ReadmissionInterval: time.Minute}},
		{name: "negative max streams", options: WatchStreamOptions{MaxStreams: -1}, wantErr: true},
		{name: "negative streams per reader", options: WatchStreamOptions{MaxStreamsPerReader: -1}, wantErr: true},
		{name: "negative opens per second", options: WatchStreamOptions{OpensPerSecond: -0.5}, wantErr: true},
		{name: "negative open burst", options: WatchStreamOptions{OpenBurst: -1}, wantErr: true},
		{name: "negative heartbeat", options: WatchStreamOptions{HeartbeatInterval: -time.Second}, wantErr: true},
		{name: "negative readmission", options: WatchStreamOptions{ReadmissionInterval: -time.Second}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.options.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

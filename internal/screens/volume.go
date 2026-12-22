package screens

import (
	"encoding/json"
	"fmt"
	"math"
)

// Volume is how loud a TV is.
type Volume struct {
	Level float64 `json:"level"` // 0 to 1
	Muted bool    `json:"muted"`
	// Known is false until the TV said so or it was set from here. Level is
	// then only a guess.
	Known bool `json:"known"`
}

// ---------- Google Cast ----------

// The TV sends its volume with every receiver status, which also comes when
// someone changes it with the TV's own remote.
func (k *castConn) keepVolume(r castReply) {
	var st struct {
		Volume *struct {
			Level   *float64 `json:"level"`
			Muted   bool     `json:"muted"`
			Control string   `json:"controlType"`
		} `json:"volume"`
	}
	if json.Unmarshal(r.Status, &st) != nil || st.Volume == nil {
		return
	}
	v := st.Volume
	k.mu.Lock()
	defer k.mu.Unlock()
	if v.Level == nil || v.Control == "fixed" {
		k.vol = nil
		return
	}
	k.vol = &Volume{Level: clampLevel(*v.Level), Muted: v.Muted, Known: true}
}

func (k *castConn) Volume() *Volume {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.vol // replaced, never changed
}

func (k *castConn) SetVolume(level float64, muted bool) error {
	was := k.Volume()
	if was == nil {
		return ErrVolume
	}
	// One property per message, as Google's own senders do.
	if level = clampLevel(level); level != was.Level {
		if err := k.volume(msg{"level": level}); err != nil {
			return err
		}
	}
	if muted != was.Muted {
		return k.volume(msg{"muted": muted})
	}
	return nil
}

func (k *castConn) volume(v msg) error {
	r, err := k.ask(castPlatform, nsReceiver, msg{"type": "SET_VOLUME", "volume": v}, castAsk)
	if err == nil && r.Type != "RECEIVER_STATUS" {
		err = fmt.Errorf("the TV refused (%s)", r.fault())
	}
	return err
}

// ---------- FCast v3 ----------

const (
	fcVolumeUpdate = 7
	fcSetVolume    = 8
)

// A player reports its volume only when something else changes it, and has
// no mute: a silent one is muted, and its last level is kept to go back to.
func (k *fcastConn) keepVolume(level float64) {
	level = clampLevel(level)
	k.mu.Lock()
	defer k.mu.Unlock()
	if level == 0 && k.vol.Known && k.vol.Level > 0 {
		k.vol.Muted = true
		return
	}
	k.vol = Volume{Level: level, Known: true}
}

func (k *fcastConn) Volume() *Volume {
	k.mu.Lock()
	defer k.mu.Unlock()
	v := k.vol
	if !v.Known {
		v.Level = 1 // where players start
	}
	return &v
}

func (k *fcastConn) SetVolume(level float64, muted bool) error {
	level = clampLevel(level)
	out := level
	if muted {
		out = 0
	}
	if err := k.send(fcSetVolume, msg{"volume": out}); err != nil {
		return err
	}
	k.mu.Lock()
	k.vol = Volume{Level: level, Muted: muted, Known: true}
	k.mu.Unlock()
	return nil
}

func clampLevel(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return max(0, min(v, 1))
}

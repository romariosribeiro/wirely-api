package engine

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"testing"
)

// A short Ogg/Opus fixture containing silence followed by a 440 Hz tone.
const opusWaveformFixture = "T2dnUwACAAAAAAAAAADRjNsVAAAAAFVqGD8BE09wdXNIZWFkAQE4AYC7AAAAAABPZ2dTAAAAAAAAAAAAANGM2xUBAAAAFQzIzwE+T3B1c1RhZ3MNAAAATGF2ZjYwLjE2LjEwMAEAAAAdAAAAZW5jb2Rlcj1MYXZjNjAuMzEuMTAyIGxpYm9wdXNPZ2dTAAQ4LgAAAAAAANGM2xUCAAAAzPaIig0UFBQUFBQUFBQUFBQUC0ELC+RTFUvyAAAAAAAAAAAAAAALQQwG4LMOxgAAAAAAAAAAAAAAAAtBDAbgsw7GAAAAAAAAAAAAAAAAC0EMBuCzDsYAAAAAAAAAAAAAAAALQQwG4LMOxgAAAAAAAAAAAAAAAAtBDAbgsw7GAAAAAAAAAAAAAAAACLwNQmZuVKtoOU0WjRnIaq9dARcLQQC2gh3aIU3HBMYjfVVPv6oy6AirNMr6/uLJOm3aUqjYSAlVerigCwGrFgD+ysfRjzD8jcMAzrmo6eULQQGwZ3AYn3iJAGm1oh1YNEnAAAtBALGoAOmEhCkVEefYH+rUp9rmCAZwdTAYvWNS7PIGWEGH9sDk7zg="

func TestOggOpusWaveformReflectsSoundLevels(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(opusWaveformFixture)
	if err != nil {
		t.Fatal(err)
	}
	waveform := oggOpusWaveform(context.Background(), data)
	if len(waveform) != 64 {
		t.Fatalf("expected 64 amplitude values, got %d", len(waveform))
	}
	var firstHalf, secondHalf int
	var peak byte
	for index, amplitude := range waveform {
		peak = max(peak, amplitude)
		if index < len(waveform)/2 {
			firstHalf += int(amplitude)
		} else {
			secondHalf += int(amplitude)
		}
	}
	if peak != 100 || secondHalf == 0 || secondHalf < 5*firstHalf {
		t.Fatalf("waveform does not reflect silence followed by a tone: %v", waveform)
	}
	if got := oggOpusWaveform(context.Background(), data[:len(data)-1]); got != nil {
		t.Fatal("truncated audio was assigned a waveform")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := oggOpusWaveform(ctx, data); got != nil {
		t.Fatal("canceled request continued decoding")
	}
}

func TestOggOpusWaveformSupportsNonzeroInitialGranule(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(opusWaveformFixture)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := readOggPage(data)
	if !ok {
		t.Fatal("missing OpusHead page")
	}
	_, audioPage, ok := readOggPage(rest)
	if !ok || len(audioPage) < 27 {
		t.Fatal("missing audio page")
	}
	granule := binary.LittleEndian.Uint64(audioPage[6:14])
	binary.LittleEndian.PutUint64(audioPage[6:14], granule+48000)
	if got := oggOpusWaveform(context.Background(), data); len(got) != 64 {
		t.Fatalf("nonzero granule origin returned %d levels", len(got))
	}
}

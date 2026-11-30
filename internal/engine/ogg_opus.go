package engine

import (
	"context"
	"encoding/binary"
	"math"
	"time"

	"github.com/pion/opus"
)

const (
	oggContinued = 1
	oggBeginning = 2
	oggEnd       = 4

	opusClockRate         = 48000
	waveformSampleRate    = 8000
	waveformPoints        = 64
	waveformMaxPacketSize = 64 << 10
	waveformMaxSamples    = 5 * 60 * opusClockRate
	waveformTimeout       = 3 * time.Second
)

type oggPage struct {
	flags   byte
	serial  uint32
	granule uint64
	lacing  []byte
	payload []byte
}

func readOggPage(data []byte) (oggPage, []byte, bool) {
	const headerSize = 27
	if len(data) < headerSize || string(data[:4]) != "OggS" || data[4] != 0 {
		return oggPage{}, nil, false
	}
	payloadStart := headerSize + int(data[26])
	if payloadStart > len(data) {
		return oggPage{}, nil, false
	}
	lacing := data[headerSize:payloadStart]
	pageEnd := payloadStart
	for _, size := range lacing {
		pageEnd += int(size)
	}
	if pageEnd > len(data) {
		return oggPage{}, nil, false
	}
	return oggPage{
		flags: data[5], serial: binary.LittleEndian.Uint32(data[14:18]),
		granule: binary.LittleEndian.Uint64(data[6:14]), lacing: lacing, payload: data[payloadStart:pageEnd],
	}, data[pageEnd:], true
}

type oggOpusTrack struct {
	serial        uint32
	preSkip       uint64
	samples       uint64
	channels      byte
	mappingFamily byte
}

// Ogg Opus granule positions count samples at 48 kHz, including the pre-skip.
// A recognized Opus stream may have an unknown duration if its end page is absent.
func readOggOpusTrack(data []byte) (oggOpusTrack, bool) {
	page, rest, ok := readOggPage(data)
	if !ok || page.flags&oggBeginning == 0 || len(page.lacing) == 0 || page.lacing[0] < 19 || string(page.payload[:8]) != "OpusHead" {
		return oggOpusTrack{}, false
	}
	track := oggOpusTrack{
		serial: page.serial, preSkip: uint64(binary.LittleEndian.Uint16(page.payload[10:12])),
		channels: page.payload[9], mappingFamily: page.payload[18],
	}
	for ok {
		if page.serial == track.serial && page.flags&oggEnd != 0 {
			if page.granule > track.preSkip {
				track.samples = page.granule - track.preSkip
			}
			break
		}
		page, rest, ok = readOggPage(rest)
	}
	return track, true
}

func oggOpusInfo(data []byte) (seconds uint32, opus bool) {
	track, opus := readOggOpusTrack(data)
	if track.samples == 0 || track.samples > uint64(math.MaxUint32)*opusClockRate {
		return 0, opus
	}
	return uint32(max(1, track.samples/opusClockRate)), opus
}

// oggOpusWaveform measures the playable samples without re-encoding the file.
// On unsupported or incomplete audio, a nil waveform keeps the voice note sendable.
func oggOpusWaveform(ctx context.Context, data []byte) []byte {
	track, ok := readOggOpusTrack(data)
	if !ok || track.samples == 0 || track.samples > waveformMaxSamples || track.mappingFamily != 0 || (track.channels != 1 && track.channels != 2) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, waveformTimeout)
	defer cancel()
	decoder, err := opus.NewDecoderWithOutput(waveformSampleRate, 1)
	if err != nil {
		return nil
	}
	const sampleStep = opusClockRate / waveformSampleRate
	const maxFrameSamples = waveformSampleRate * 120 / 1000
	var frame [maxFrameSamples]int16
	var sums [waveformPoints]float64
	var counts [waveformPoints]uint32
	var packet []byte
	var pagePCM []int16
	var packetIndex int
	var position uint64
	var playableSamples uint64
	var end uint64
	for len(data) > 0 {
		page, rest, ok := readOggPage(data)
		if !ok {
			return nil
		}
		data = rest
		if page.serial != track.serial {
			continue
		}
		if (page.flags&oggContinued != 0) != (len(packet) != 0) {
			return nil
		}
		payload := page.payload
		pagePCM = pagePCM[:0]
		for _, size := range page.lacing {
			if ctx.Err() != nil || len(packet)+int(size) > waveformMaxPacketSize {
				return nil
			}
			packet = append(packet, payload[:size]...)
			payload = payload[size:]
			if size == 255 {
				continue
			}
			switch packetIndex {
			case 0: // OpusHead was checked before decoding.
			case 1:
				if len(packet) < 8 || string(packet[:8]) != "OpusTags" {
					return nil
				}
			default:
				count, err := decoder.DecodeToInt16(packet, frame[:])
				if err != nil || count <= 0 || count > len(frame) {
					return nil
				}
				pagePCM = append(pagePCM, frame[:count]...)
			}
			packetIndex++
			packet = packet[:0]
		}
		if len(pagePCM) > 0 && playableSamples == 0 {
			// The first audio page can start at a nonzero granule (RFC 7845 §4.5).
			var origin uint64
			decodedSamples := uint64(len(pagePCM)) * sampleStep
			if page.granule != math.MaxUint64 && page.granule > decodedSamples {
				origin = page.granule - decodedSamples
			}
			if origin >= track.samples {
				return nil
			}
			playableSamples = track.samples - origin
			end = track.preSkip + playableSamples
		}
		for _, sample := range pagePCM {
			if position >= track.preSkip && position < end {
				index := (position - track.preSkip) * waveformPoints / playableSamples
				amplitude := float64(sample)
				sums[index] += amplitude * amplitude
				counts[index]++
			}
			position += sampleStep
		}
		if page.flags&oggEnd != 0 {
			if len(packet) != 0 || playableSamples == 0 || position < end {
				return nil
			}
			return normalizeWaveform(sums, counts)
		}
	}
	return nil
}

func normalizeWaveform(sums [waveformPoints]float64, counts [waveformPoints]uint32) []byte {
	waveform := make([]byte, waveformPoints)
	var maxPower float64
	for i, count := range counts {
		if count > 0 {
			sums[i] /= float64(count)
			maxPower = max(maxPower, sums[i])
		}
	}
	if maxPower > 0 {
		for i, power := range sums {
			waveform[i] = byte(math.Round(100 * math.Sqrt(power/maxPower)))
		}
	}
	return waveform
}

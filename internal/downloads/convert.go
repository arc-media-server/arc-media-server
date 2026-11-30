package downloads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ams/internal/diskspace"
	"ams/internal/mediaexec"
	"ams/internal/probe"
	"ams/internal/store"
	"ams/internal/transcode"
)

type Quality struct {
	ID        string `json:"id"`
	MaxHeight int    `json:"max_height"`
	VideoKbps int    `json:"video_kbps"`
}

var qualities = []Quality{{"1080p", 1080, 8000}, {"720p", 720, 4000}, {"480p", 480, 1500}}

func Qualities() []Quality { return append([]Quality(nil), qualities...) }

func LookupQuality(id string) (Quality, bool) {
	for _, q := range qualities {
		if q.ID == id {
			return q, true
		}
	}
	return Quality{}, false
}

const (
	convertedFilename = "media.mp4"
	maxConvertedFile  = int64(8 << 30)
	maxConvertedTotal = int64(32 << 30)
	maxSmallAssets    = int64(256 << 20)
	freeSpaceReserve  = uint64(512 << 20)
)

// AcquireHardware returns a zero device when hardware conversion is disabled or unavailable.
type AcquireHardware func(context.Context) (context.Context, transcode.HardwareDevice, func(), error)

type conversion struct {
	ffmpeg   func() string
	probe    func(context.Context, string) (*probe.Result, error)
	caps     func() transcode.Capabilities
	hardware AcquireHardware
}

// ConfigureConversion is called once before the worker or API starts.
func (m *Manager) ConfigureConversion(ffmpeg func() string, inspect func(context.Context, string) (*probe.Result, error), caps func() transcode.Capabilities) {
	m.conversion = conversion{ffmpeg: ffmpeg, probe: inspect, caps: caps}
}

// ConfigureHardware is called before the worker starts.
func (m *Manager) ConfigureHardware(acquire AcquireHardware) {
	m.conversion.hardware = acquire
}

func (m *Manager) ConversionAvailable() bool {
	return m.BundlesAvailable() && m.conversion.probe != nil && m.conversion.ffmpeg != nil && m.conversion.ffmpeg() != ""
}

type conversionFailure string

func (e conversionFailure) Error() string { return string(e) }

func (m *Manager) convert(ctx context.Context, d *store.Download, file *store.MediaFile, stage string, b *Bundle) error {
	q, ok := LookupQuality(d.Quality)
	if !ok || !m.ConversionAvailable() {
		return conversionFailure("conversion_unavailable")
	}
	ffmpeg := m.conversion.ffmpeg()
	limit, err := m.bundles.availableConvertedBytes()
	if err != nil || limit <= 8<<20 {
		return conversionFailure("conversion_storage_limit")
	}

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Stop the encoder and output verification promptly if the record or access is revoked.
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-ticker.C:
				if _, err := m.store.DownloadSource(cctx, d); err != nil {
					cancel()
					return
				}
				info, err := os.Stat(file.Path)
				if err != nil || !info.Mode().IsRegular() || info.Size() != d.SourceSize || info.ModTime().UnixNano() != d.SourceMTimeNS {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-monitorDone }()
	conversionError := func(reason conversionFailure) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if cctx.Err() != nil {
			return conversionFailure("source_or_access_changed")
		}
		return reason
	}

	source, err := m.conversion.probe(cctx, file.Path)
	if err != nil || source == nil || source.DurationMS <= 0 {
		return conversionError("conversion_source_unreadable")
	}
	var toneMap, fastToneMap, video bool
	var audio *probe.Stream
	for _, stream := range source.Streams {
		switch stream.Kind {
		case "video":
			video = true
			if stream.DolbyVision && stream.DolbyVisionProfile == 5 {
				return conversionFailure("conversion_video_unsupported")
			}
			toneMap = toneMap || stream.ColorTransfer == "smpte2084" || stream.ColorTransfer == "arib-std-b67"
		case "audio":
			if audio == nil || (stream.IsDefault && !audio.IsDefault) {
				audio = &stream
			}
		case "subtitle":
			b.Unavailable = append(b.Unavailable, MissingAsset{"subtitle", "embedded_not_converted", stream.Language})
		}
	}
	if !video {
		return conversionFailure("conversion_video_unsupported")
	}
	if toneMap {
		if m.conversion.caps == nil {
			return conversionFailure("conversion_tone_mapping_unavailable")
		}
		caps := m.conversion.caps()
		if !caps.ToneMapping {
			return conversionFailure("conversion_tone_mapping_unavailable")
		}
		fastToneMap = caps.FastToneMap
	}

	out := filepath.Join(stage, convertedFilename)
	filters := transcode.SoftwareVideoFilters(q.MaxHeight, toneMap, fastToneMap)
	input := []string{"-i", file.Path, "-map", "0:V:0"}
	if audio != nil {
		input = append(input, "-map", "0:"+strconv.Itoa(audio.Index),
			"-metadata:s:a:0", "language="+audio.Language, "-metadata:s:a:0", "title="+audio.Title)
	}
	var attemptLimit int64
	err = m.encodeWithHardware(cctx, d, out, func(encodeCtx context.Context, device transcode.HardwareDevice) error {
		attemptLimit = limit
		if free, freeErr := diskspace.Available(stage); freeErr == nil {
			if free <= freeSpaceReserve {
				return conversionFailure("conversion_storage_limit")
			}
			attemptLimit = min(attemptLimit, int64(min(free-freeSpaceReserve, uint64(maxConvertedFile))))
		}
		if attemptLimit <= 8<<20 {
			return conversionFailure("conversion_storage_limit")
		}
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-xerror", "-nostats", "-progress", "pipe:1", "-threads", "2"}
		if device.Encoder != "" {
			hardwareInput, video := device.DownloadVideoArgs(filters, q.VideoKbps)
			args = append(args, hardwareInput...)
			args = append(args, input...)
			args = append(args, "-filter_threads", "2")
			args = append(args, video...)
		} else {
			args = append(args, input...)
			kbps := strconv.Itoa(q.VideoKbps) + "k"
			args = append(args, "-filter_threads", "2", "-vf", strings.Join(filters, ","),
				"-c:v", "libx264", "-threads:v", "2", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p",
				"-maxrate", kbps, "-bufsize", strconv.Itoa(q.VideoKbps*2)+"k")
		}
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "160k", "-map_metadata", "-1",
			"-movflags", "+faststart", "-fs", strconv.FormatInt(attemptLimit, 10), "-f", "mp4", out)
		cmd := mediaexec.CommandContext(encodeCtx, ffmpeg, args...)
		device.ConfigureCommand(cmd)
		return m.encode(d.Revision, source.DurationMS, cmd)
	})
	if err != nil {
		var reason conversionFailure
		if errors.As(err, &reason) {
			return conversionError(reason)
		}
		return conversionError("conversion_encoder_failed")
	}
	f, err := os.Open(out)
	if err != nil {
		return conversionFailure("conversion_output_unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return conversionFailure("conversion_output_unavailable")
	}
	// FFmpeg may exit successfully when -fs ends an encode early. Verify the completed output.
	if info.Size() >= attemptLimit-(1<<20) {
		return conversionFailure("conversion_storage_limit")
	}
	result, err := m.conversion.probe(cctx, out)
	if err != nil || result == nil || result.DurationMS <= 0 || result.DurationMS+1000 < source.DurationMS {
		return conversionError("conversion_output_incomplete")
	}
	streams := make([]store.Stream, 0, len(result.Streams))
	hasVideo := false
	for _, s := range result.Streams {
		if s.Kind == "video" && s.Codec == "h264" && s.Height > 0 && s.Width > 0 {
			hasVideo = true
		}
		streams = append(streams, store.Stream{
			Index: s.Index, Kind: s.Kind, Codec: s.Codec, Profile: s.Profile,
			Width: s.Width, Height: s.Height, AspectRatio: s.AspectRatio, FrameRate: s.FrameRate,
			PixFmt: s.PixFmt, BitDepth: s.BitDepth, ColorTransfer: s.ColorTransfer, ColorPrimaries: s.ColorPrimaries,
			Channels: s.Channels, ChannelLayout: s.ChannelLayout, Language: s.Language, Title: s.Title,
			IsDefault: s.IsDefault, Bitrate: s.Bitrate,
		})
	}
	if !hasVideo {
		return conversionFailure("conversion_output_incomplete")
	}
	h := sha256.New()
	buf := make([]byte, 256<<10)
	for {
		if cctx.Err() != nil {
			return conversionError("conversion_output_unavailable")
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return conversionFailure("conversion_output_unavailable")
		}
	}
	b.Item.Container, b.Item.DurationMS, b.Item.Streams = result.Container, result.DurationMS, streams
	b.Media = &BundleAsset{ID: d.Revision, Role: "media", MediaType: "video/mp4", Size: info.Size(),
		SHA256: hex.EncodeToString(h.Sum(nil)), MTimeNS: info.ModTime().UnixNano()}
	d.OutputSize, d.SHA256 = b.Media.Size, b.Media.SHA256
	return nil
}

package channels

import (
	"net/url"
	"strconv"
	"strings"
)

// VODStreamPrefix names the go2rtc streams tvlive registers for movies and episodes:
// tvlive_vod10_<m|e><id>_<step>, the file from step × VODStepSeconds on (go2rtc cannot seek
// a stream with viewers: a jump is a new stream at another step).
const VODStreamPrefix = "tvlive_vod10_"

// VODStepSeconds: the seek points are this far apart (go2rtc's config has an input
// template per point: <prefix>_<step> with -ss <step × VODStepSeconds>). Was 60 (a whole
// minute) until 2026-12-10: a jump replayed up to 59 s.
const VODStepSeconds = 10

// VODMaxStep is the last step with a seek template in go2rtc's config (6 hours).
const VODMaxStep = 6 * 3600 / VODStepSeconds

// VODStreamName names a movie's ("movie") or episode's ("episode") stream from step.
func VODStreamName(kind string, id int64, step int) string {
	k := "m"
	if kind == "episode" {
		k = "e"
	}
	step = max(0, min(step, VODMaxStep))
	return VODStreamPrefix + k + strconv.FormatInt(id, 10) + "_" + strconv.Itoa(step)
}

// ParseVODStream reads a VODStreamName back.
func ParseVODStream(name string) (kind string, id int64, step int, ok bool) {
	rest, found := strings.CutPrefix(name, VODStreamPrefix)
	if !found || len(rest) < 4 {
		return "", 0, 0, false
	}
	switch rest[0] {
	case 'm':
		kind = "movie"
	case 'e':
		kind = "episode"
	default:
		return "", 0, 0, false
	}
	idPart, stepPart, found := strings.Cut(rest[1:], "_")
	if !found {
		return "", 0, 0, false
	}
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil || id <= 0 {
		return "", 0, 0, false
	}
	step, err = strconv.Atoi(stepPart)
	if err != nil || step < 0 || step > VODMaxStep {
		return "", 0, 0, false
	}
	return kind, id, step, true
}

// VODStreamSource is the go2rtc source of a file from step: the input template
// <inputPrefix>_<step> (in go2rtc's config: -re -ss <step × VODStepSeconds>, GPU decoding) and the
// video re-encoded with the video template (go2rtc's MSE plays B-frames out of order).
// "" when go2rtc cannot take the URL.
func VODStreamSource(fileURL, inputPrefix string, step int, video string) string {
	u, err := url.Parse(fileURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		strings.ContainsAny(fileURL, " \t\r\n#") {
		return ""
	}
	return "ffmpeg:" + fileURL + "#input=" + inputPrefix + "_" + strconv.Itoa(step) + "#video=" + video + "#audio=aac"
}

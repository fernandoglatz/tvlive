package channels

import "strings"

// ChannelReencodeSource is the go2rtc source for a stream channel whose video has
// B-frames (ReordersFrames): go2rtc's MSE output plays those out of order, so ffmpeg
// decodes the video and encodes it again without them, with two templates from go2rtc's
// config (its `ffmpeg:` section): input (e.g. one that opens the GPU) and video (the
// encoder). "" when go2rtc cannot take the URL or a template name is missing or odd.
func ChannelReencodeSource(streamURL, input, video string) string {
	if ChannelStreamSource(streamURL, "", false) == "" || !templateName(input) || !templateName(video) {
		return ""
	}
	return "ffmpeg:" + streamURL + "#video=" + video + "#audio=aac#input=" + input
}

// templateName: a go2rtc template name that cannot smuggle other go2rtc parameters.
func templateName(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n#=&")
}

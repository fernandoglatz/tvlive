package channels

import (
	"encoding/base64"
	"strings"
)

// ReordersFrames reads the H.264 SPS in a go2rtc producer's SDP (sprop-parameter-sets)
// and tells whether the video reorders frames (B-frames). go2rtc's MSE output plays such
// video out of order (it looks like low fps), so these channels get re-encoded.
// known is false when the SDP has no readable SPS, or the SPS does not say: no VUI
// bitstream_restriction, outside the Baseline profile (which has no B-frames).
func ReordersFrames(sdp string) (reorders, known bool) {
	nal := firstSPS(sdp)
	if len(nal) < 4 || nal[0]&0x1f != 7 {
		return false, false
	}
	defer func() {
		if recover() != nil { // cut short: the reader ran past the end
			reorders, known = false, false
		}
	}()
	return readSPS(&bitReader{b: unescapeRBSP(nal[1:])}, &spsFields{})
}

// Interlaced reads the H.264 SPS in a go2rtc producer's SDP and tells whether the video
// is interlaced (frame_mbs_only_flag 0: fields, as broadcast 1080i). Browsers' MSE players
// can play such video slower than real time (2026-12-10: CNN looked like slow motion).
// known is false when the SDP has no readable SPS.
func Interlaced(sdp string) (interlaced, known bool) {
	nal := firstSPS(sdp)
	if len(nal) < 4 || nal[0]&0x1f != 7 {
		return false, false
	}
	f := &spsFields{}
	func() {
		defer func() { _ = recover() }() // cut short past the flag: what was read stands
		readSPS(&bitReader{b: unescapeRBSP(nal[1:])}, f)
	}()
	return f.interlaced, f.interlacedKnown
}

// spsFields is what readSPS notes on its way to the VUI.
type spsFields struct {
	interlaced, interlacedKnown bool
}

// firstSPS returns the first NAL unit of the H.264 sprop-parameter-sets in the SDP.
func firstSPS(sdp string) []byte {
	_, v, ok := strings.Cut(sdp, "sprop-parameter-sets=")
	if !ok {
		return nil
	}
	if j := strings.IndexAny(v, ",; \r\n"); j >= 0 {
		v = v[:j]
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	}
	if err != nil {
		return nil
	}
	return b
}

// unescapeRBSP drops the emulation prevention bytes (00 00 03 -> 00 00).
func unescapeRBSP(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, x := range b {
		if zeros >= 2 && x == 3 {
			zeros = 0
			continue
		}
		out = append(out, x)
		if x == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// readSPS walks seq_parameter_set_data (H.264 7.3.2.1.1) up to the VUI's
// max_num_reorder_frames. It panics past the end of the data (see ReordersFrames).
func readSPS(r *bitReader, f *spsFields) (reorders, known bool) {
	profile := r.u(8)
	r.u(16) // constraint flags, level
	r.ue()  // seq_parameter_set_id
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chroma := r.ue()
		if chroma == 3 {
			r.u(1) // separate_colour_plane_flag
		}
		r.ue()           // bit_depth_luma_minus8
		r.ue()           // bit_depth_chroma_minus8
		r.u(1)           // qpprime_y_zero_transform_bypass_flag
		if r.u(1) == 1 { // seq_scaling_matrix_present_flag
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := 0; i < lists; i++ {
				if r.u(1) == 1 {
					size := 16
					if i >= 6 {
						size = 64
					}
					r.scalingList(size)
				}
			}
		}
	}
	r.ue()          // log2_max_frame_num_minus4
	switch r.ue() { // pic_order_cnt_type
	case 0:
		r.ue() // log2_max_pic_order_cnt_lsb_minus4
	case 1:
		r.u(1) // delta_pic_order_always_zero_flag
		r.se() // offset_for_non_ref_pic
		r.se() // offset_for_top_to_bottom_field
		for n := r.ue(); n > 0; n-- {
			r.se()
		}
	}
	r.ue() // max_num_ref_frames
	r.u(1) // gaps_in_frame_num_value_allowed_flag
	r.ue() // pic_width_in_mbs_minus1
	r.ue() // pic_height_in_map_units_minus1
	f.interlacedKnown = true
	if r.u(1) == 0 { // frame_mbs_only_flag: 0, fields (interlaced)
		f.interlaced = true
		r.u(1) // mb_adaptive_frame_field_flag
	}
	r.u(1)           // direct_8x8_inference_flag
	if r.u(1) == 1 { // frame_cropping_flag
		r.ue()
		r.ue()
		r.ue()
		r.ue()
	}
	baseline := profile == 66
	if r.u(1) == 0 { // vui_parameters_present_flag
		return false, baseline
	}
	// vui_parameters (E.1.1)
	if r.u(1) == 1 { // aspect_ratio_info_present_flag
		if r.u(8) == 255 {
			r.u(32) // sar_width, sar_height
		}
	}
	if r.u(1) == 1 { // overscan_info_present_flag
		r.u(1)
	}
	if r.u(1) == 1 { // video_signal_type_present_flag
		r.u(4)
		if r.u(1) == 1 { // colour_description_present_flag
			r.u(24)
		}
	}
	if r.u(1) == 1 { // chroma_loc_info_present_flag
		r.ue()
		r.ue()
	}
	if r.u(1) == 1 { // timing_info_present_flag
		r.u(32)
		r.u(32)
		r.u(1)
	}
	nal := r.u(1) == 1
	if nal {
		r.hrd()
	}
	vcl := r.u(1) == 1
	if vcl {
		r.hrd()
	}
	if nal || vcl {
		r.u(1) // low_delay_hrd_flag
	}
	r.u(1)           // pic_struct_present_flag
	if r.u(1) == 0 { // bitstream_restriction_flag
		return false, baseline
	}
	r.u(1) // motion_vectors_over_pic_boundaries_flag
	r.ue() // max_bytes_per_pic_denom
	r.ue() // max_bits_per_mb_denom
	r.ue() // log2_max_mv_length_horizontal
	r.ue() // log2_max_mv_length_vertical
	return r.ue() > 0, true
}

// bitReader reads an RBSP bit by bit; reading past the end panics (index out of range).
type bitReader struct {
	b []byte
	p int
}

func (r *bitReader) u(n int) uint64 {
	var v uint64
	for range n {
		v = v<<1 | uint64(r.b[r.p>>3]>>(7-uint(r.p&7))&1)
		r.p++
	}
	return v
}

// ue reads an unsigned Exp-Golomb number.
func (r *bitReader) ue() uint64 {
	zeros := 0
	for r.u(1) == 0 {
		zeros++
		if zeros > 31 {
			panic("exp-golomb too long")
		}
	}
	return 1<<uint(zeros) - 1 + r.u(zeros)
}

// se reads a signed Exp-Golomb number (only skipped here).
func (r *bitReader) se() { r.ue() }

func (r *bitReader) scalingList(size int) {
	last, next := int64(8), int64(8)
	for range size {
		if next != 0 {
			k := r.ue()
			delta := int64(k+1) / 2
			if k%2 == 0 {
				delta = -delta
			}
			next = (last + delta + 256) % 256
		}
		if next != 0 {
			last = next
		}
	}
}

// hrd skips hrd_parameters (E.1.2).
func (r *bitReader) hrd() {
	count := r.ue() + 1 // cpb_cnt_minus1 + 1
	r.u(8)              // bit_rate_scale, cpb_size_scale
	for range count {
		r.ue() // bit_rate_value_minus1
		r.ue() // cpb_size_value_minus1
		r.u(1) // cbr_flag
	}
	r.u(20) // four 5-bit lengths and delays
}

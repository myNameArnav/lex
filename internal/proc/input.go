package proc

// LocalInput are the ffmpeg or ffprobe arguments that open a library file.
// FFmpeg may then only read local files for it, whatever the file refers to:
// some formats, such as playlists, name others by address. Live TV has its
// own list, as its streams do come from the network.
func LocalInput(path string) []string {
	return []string{"-protocol_whitelist", "file", "-i", path}
}

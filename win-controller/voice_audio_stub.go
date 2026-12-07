//go:build !windows

package main

func playMP3OnTV(mp3Data []byte) error {
	return nil
}

func speakOfflineSAPI(text string) error {
	return nil
}

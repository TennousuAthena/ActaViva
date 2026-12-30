//go:build !darwin && !ios && !linux

package verify

func peakRSSBytes() uint64 { return 0 }

package library

import "meikotag/internal/filemove"

func moveNew(from, to string) error { return filemove.New(from, to) }

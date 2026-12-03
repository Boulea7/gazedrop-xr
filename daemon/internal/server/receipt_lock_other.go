//go:build !darwin && !linux

package server

import "os"

func lockReceiptDirectory(string) (*os.File, error) { return nil, nil }

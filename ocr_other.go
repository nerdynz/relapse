//go:build !darwin

package main

import (
	"errors"
	"image"
)

func recognizeText(*image.RGBA) ([]recognizedLine, error) { return nil, errors.ErrUnsupported }

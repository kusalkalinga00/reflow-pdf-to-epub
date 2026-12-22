package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ocr"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

// Limits are variables so tests can exercise over-cap answers without
// allocating the production-sized frames.
var (
	serveResultLimit uint64 = maxResultBytes
	serveEPUBLimit   uint64 = maxEPUBBytes
)

// Serve handles one request on the child side: read the header and PDF from
// in, convert once, write progress/result/EPUB or error frames to out, and
// keep diagnostics on logw. It always closes the converter it creates.
func Serve(ctx context.Context, in io.Reader, out io.Writer, logw io.Writer) error {
	if logw == nil {
		logw = io.Discard
	}
	fw := newFrameWriter(out)
	fail := func(err error) error {
		_ = writeErrorFrame(fw, err)
		return err
	}

	req, err := readRequest(in)
	if err != nil {
		return fail(err)
	}

	// One in-memory copy of the PDF: the child never needs the bytes again
	// from the pipe, and convert works from a ReaderAt.
	pdf := make([]byte, req.Size)
	if _, err := io.ReadFull(in, pdf); err != nil {
		return fail(fmt.Errorf("read PDF: %w", err))
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan struct{})
	defer close(finished)

	// The parent keeps stdin open for as long as the child lives. EOF or a
	// read error after the PDF means the parent is gone; cancel the
	// conversion, and exit after a short grace period if it ignores that.
	go func() {
		var one [1]byte
		for {
			if _, err := in.Read(one[:]); err != nil {
				break
			}
		}
		cancel()
		timer := time.NewTimer(stdinGrace)
		defer timer.Stop()
		select {
		case <-finished:
		case <-timer.C:
			fmt.Fprintln(logw, "worker: conversion did not stop after stdin closed")
			os.Exit(1)
		}
	}()

	var recognizer ocr.Recognizer
	if req.OCR {
		rec, err := ocr.NewTesseract()
		if err != nil {
			return fail(err)
		}
		recognizer = rec
	}

	var validator *validate.EpubCheck
	if req.Validate {
		v, err := validate.NewEpubCheck()
		if err != nil {
			return fail(err)
		}
		validator = v
	}

	converter, err := convert.New(convert.Options{OCR: recognizer, Validator: validator})
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := converter.Close(); err != nil {
			fmt.Fprintln(logw, "worker: close converter:", err)
		}
	}()

	var progressErr error
	result, runErr := converter.Run(runCtx, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{
		Name:     req.Name,
		Password: req.Password,
		Progress: func(p convert.Progress) {
			if progressErr != nil {
				return
			}
			payload, err := json.Marshal(progressWire{Stage: p.Stage, Done: p.Done, Total: p.Total})
			if err != nil {
				progressErr = err
				cancel()
				return
			}
			if err := fw.write(frameProgress, payload); err != nil {
				progressErr = err
				cancel()
			}
		},
	})
	if progressErr != nil {
		return fail(progressErr)
	}
	if runErr != nil {
		return fail(runErr)
	}

	payload, err := json.Marshal(toWire(result))
	if err != nil {
		return fail(err)
	}
	// Check both payloads before writing either frame: once the result frame
	// is out, an over-cap EPUB could only be reported as a protocol error.
	if uint64(len(payload)) > serveResultLimit {
		return fail(fmt.Errorf("result frame is %d bytes, limit is %d", len(payload), serveResultLimit))
	}
	if uint64(len(result.EPUB)) > serveEPUBLimit {
		return fail(fmt.Errorf("EPUB frame is %d bytes, limit is %d", len(result.EPUB), serveEPUBLimit))
	}
	if err := fw.write(frameResult, payload); err != nil {
		return err
	}
	return fw.write(frameEPUB, result.EPUB)
}

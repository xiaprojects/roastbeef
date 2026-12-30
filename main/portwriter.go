/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	portwriter.go: writes to a serial device that RB-01 has open for reading.
*/

package main

import (
	"errors"
	"sync"
	"syscall"
)

// portWriter is a second handle on an open serial device, that never blocks. A write through
// the reader's own handle could wait for a device that has stopped reading, and closing the
// port would then wait too, with every other port its manager serves.
type portWriter struct {
	mu sync.Mutex // never held for long: a write does not wait
	fd int        // -1 when closed
}

func openPortWriter(dev string) (*portWriter, error) {
	fd, err := syscall.Open(dev, syscall.O_WRONLY|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return &portWriter{fd: fd}, nil
}

// write writes one whole line. With no room for all of it the line is lost, and the error
// says so: the receiver drops the half line, which has no checksum.
func (w *portWriter) write(line []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fd < 0 {
		return errors.New("the port is closed")
	}
	n, err := syscall.Write(w.fd, line)
	if err == nil && n < len(line) {
		err = syscall.EAGAIN
	}
	return err
}

func (w *portWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fd >= 0 {
		syscall.Close(w.fd)
		w.fd = -1
	}
}

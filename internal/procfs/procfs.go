// Package procfs reads which processes have which files open from Linux's
// /proc, for machines without lsof. It reads only this user's processes, and
// a process that cannot be read, or ends while it is read, is skipped.
package procfs

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Root is the proc file system; replaced in tests.
var Root = "/proc"

// Open is one file a process has open.
type Open struct {
	PID int
	// Command is the process's name, as in /proc/<pid>/comm.
	Command string
	Path    string
	// Mode is "r" for reading, "w" for writing, "u" for both, as lsof says.
	Mode string
}

// OpenFiles lists the files open in uid's processes whose command matches.
// A nil match takes every process.
func OpenFiles(uid int, match func(command string) bool) ([]Open, error) {
	entries, err := os.ReadDir(Root)
	if err != nil {
		return nil, err
	}
	var found []Open
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(Root, entry.Name())
		if !ownedBy(dir, uid) {
			continue
		}
		command := readComm(dir)
		if match != nil && !match(command) {
			continue
		}
		fds, err := os.ReadDir(filepath.Join(dir, "fd"))
		if err != nil {
			continue
		}
		for _, fd := range fds {
			path, err := os.Readlink(filepath.Join(dir, "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(path, "/") {
				// Sockets, pipes and anonymous files have no path.
				continue
			}
			found = append(found, Open{
				PID:     pid,
				Command: command,
				Path:    strings.TrimSuffix(path, " (deleted)"),
				Mode:    mode(filepath.Join(dir, "fdinfo", fd.Name())),
			})
		}
	}
	return found, nil
}

// Openers lists the processes of uid that have path open.
func Openers(uid int, path string) ([]Open, error) {
	all, err := OpenFiles(uid, nil)
	if err != nil {
		return nil, err
	}
	var found []Open
	for _, open := range all {
		if open.Path == path {
			found = append(found, open)
		}
	}
	return found, nil
}

// Process describes a process: its parent, whether it has a terminal, and
// its command line.
type Process struct {
	Parent      int
	HasTerminal bool
	CommandLine string
}

// Describe reads a process's parent, terminal and command line.
func Describe(pid int) (Process, error) {
	dir := filepath.Join(Root, strconv.Itoa(pid))
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return Process{}, err
	}
	// The command name in parentheses may contain spaces and parentheses;
	// the fields after the last ")" are plain.
	end := bytes.LastIndexByte(stat, ')')
	if end < 0 {
		return Process{}, errors.New("unexpected stat")
	}
	fields := strings.Fields(string(stat[end+1:]))
	// state, ppid, pgrp, session, tty_nr
	if len(fields) < 5 {
		return Process{}, errors.New("unexpected stat")
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return Process{}, err
	}
	tty, _ := strconv.Atoi(fields[4])
	cmdline, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
	line := strings.TrimSpace(strings.ReplaceAll(string(cmdline), "\x00", " "))
	if line == "" {
		line = readComm(dir)
	}
	return Process{Parent: parent, HasTerminal: tty != 0, CommandLine: line}, nil
}

func ownedBy(dir string, uid int) bool {
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == uid
}

func readComm(dir string) string {
	raw, _ := os.ReadFile(filepath.Join(dir, "comm"))
	return strings.TrimSpace(string(raw))
}

// mode reads a descriptor's access mode from the flags in its fdinfo.
func mode(fdinfo string) string {
	file, err := os.Open(fdinfo)
	if err != nil {
		return ""
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	for scan.Scan() {
		value, ok := strings.CutPrefix(scan.Text(), "flags:")
		if !ok {
			continue
		}
		flags, err := strconv.ParseInt(strings.TrimSpace(value), 8, 64)
		if err != nil {
			return ""
		}
		switch flags & 3 { // O_ACCMODE
		case 0:
			return "r"
		case 1:
			return "w"
		case 2:
			return "u"
		}
	}
	return ""
}

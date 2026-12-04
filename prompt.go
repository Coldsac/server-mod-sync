package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

func promptArgs(in io.Reader, out io.Writer) ([]string, error) {
	rd := bufio.NewReader(in)
	fmt.Fprintln(out, "Satisfactory server IP (add :port if it is not 7777). An http(s) URL is an optional override:")
	addr, err := readLine(rd)
	if err != nil {
		return nil, err
	}
	if addr == "" {
		return nil, fmt.Errorf("server address is empty")
	}
	fmt.Fprintln(out, "Satisfactory install folder:")
	game, err := readLine(rd)
	if err != nil {
		return nil, err
	}
	if game == "" {
		return nil, fmt.Errorf("game folder is empty")
	}
	return []string{"-server", addr, "-game", game}, nil
}

func readLine(rd *bufio.Reader) (string, error) {
	line, err := rd.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", fmt.Errorf("read input: %w", err)
	}
	return strings.TrimSpace(line), nil
}

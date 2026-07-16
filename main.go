package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("retryget", flag.ContinueOnError)
	fs.SetOutput(stderr)
	attempts := fs.Int("attempts", 4, "maximum attempts per URL")
	base := fs.Duration("base", 200*time.Millisecond, "initial backoff delay")
	maxDelay := fs.Duration("max", 5*time.Second, "cap on a single backoff delay")
	timeout := fs.Duration("timeout", 30*time.Second, "overall deadline for the run")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: retryget <urls.txt> [flags]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("expected exactly one URL list")
	}
	policy := DefaultPolicy()
	policy.Attempts = *attempts
	policy.Base = *base
	policy.Max = *maxDelay
	if err := policy.Validate(); err != nil {
		return err
	}
	urls, err := readURLs(fs.Arg(0))
	if err != nil {
		return err
	}
	if len(urls) == 0 {
		return errors.New("URL list is empty")
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	fetcher := NewFetcher(policy)
	failures := 0
	for _, url := range urls {
		res, err := fetcher.Get(ctx, url)
		if err != nil {
			failures++
			fmt.Fprintf(stdout, "FAIL %s attempts=%d %v\n", url, res.Attempts, err)
			continue
		}
		fmt.Fprintf(stdout, "OK   %s status=%d attempts=%d bytes=%d\n", url, res.Status, res.Attempts, len(res.Body))
	}
	if failures > 0 {
		return fmt.Errorf("%d of %d URLs failed", failures, len(urls))
	}
	return nil
}

func readURLs(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var urls []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		urls = append(urls, line)
	}
	return urls, scanner.Err()
}

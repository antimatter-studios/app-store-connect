package main

import (
	"fmt"
	"os"
	"time"
)

// waitForBuild polls App Store Connect until buildNumber is VALID for the app.
// It reports only the build number and processing state, never secrets.
func waitForBuild(c Client, appID, buildNumber string, timeout time.Duration, sleep func(time.Duration)) error {
	deadline := time.Now().Add(timeout)
	lastState := ""
	for {
		builds, err := listBuilds(c, appID, "")
		if err != nil {
			return err
		}
		found := false
		for _, build := range builds {
			if build.Number != buildNumber {
				continue
			}
			found = true
			if build.ProcessingState != lastState {
				lastState = build.ProcessingState
				fmt.Fprintf(os.Stderr, "asc: waiting for build %s: state %s\n", buildNumber, lastState)
			}
			switch build.ProcessingState {
			case "VALID":
				fmt.Fprintf(os.Stderr, "asc: build %s is VALID\n", buildNumber)
				return nil
			case "FAILED", "INVALID":
				return fmt.Errorf("build %s is %s; fix the upload before applying", buildNumber, build.ProcessingState)
			}
		}
		if !found {
			if lastState != "missing" {
				lastState = "missing"
				fmt.Fprintf(os.Stderr, "asc: waiting for build %s: not uploaded yet\n", buildNumber)
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("timed out waiting for build %s to become VALID (last state: %s)", buildNumber, lastState)
		}
		sleep(5 * time.Second)
	}
}

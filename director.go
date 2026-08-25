package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func waitForDirectorToClose() error {
	reader := bufio.NewReader(os.Stdin)

	for {
		running, err := isDirectorRunning()
		if err != nil {
			return err
		}

		if !running {
			return nil
		}

		fmt.Println(
			"The panel is currently in use by the Simlinq Director.",
		)
		fmt.Println(
			"Close the Director and press Enter to retry.",
		)
		fmt.Println()

		if _, err := reader.ReadString('\n'); err != nil {
			return fmt.Errorf(
				"could not read input: %w",
				err,
			)
		}
	}
}

func isDirectorRunning() (bool, error) {
	output, err := exec.Command(
		"pgrep",
		"-x",
		"simlinq-director",
	).Output()

	if err == nil {
		return strings.TrimSpace(string(output)) != "", nil
	}

	var exitError *exec.ExitError

	if errors.As(err, &exitError) &&
		exitError.ExitCode() == 1 {

		return false, nil
	}

	return false, fmt.Errorf(
		"could not check Simlinq Director: %w",
		err,
	)
}

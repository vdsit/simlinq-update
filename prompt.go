package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func confirmFirmwareUpdate(
	device string,
	currentVersion string,
	targetVersion string,
) (bool, error) {
	displayName :=
		strings.ReplaceAll(
			device,
			"_",
			" ",
		)

	fmt.Println()

	for {
		fmt.Printf(
			"Update %s from %s to %s? [y/N]: ",
			displayName,
			currentVersion,
			targetVersion,
		)

		reader :=
			bufio.NewReader(
				os.Stdin,
			)

		input, err :=
			reader.ReadString(
				'\n',
			)

		if err != nil &&
			!errors.Is(
				err,
				io.EOF,
			) {

			return false,
				fmt.Errorf(
					"read confirmation: %w",
					err,
				)
		}

		answer :=
			strings.ToLower(
				strings.TrimSpace(
					input,
				),
			)

		switch answer {
		case "y", "yes":
			fmt.Println()

			return true, nil

		case "", "n", "no":
			fmt.Println()

			return false, nil

		default:
			fmt.Println(
				"Please enter y or n.",
			)
		}
	}
}

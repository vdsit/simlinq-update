package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"go.bug.st/serial"
)

type panelInfo struct {
	FirmwareVersion string `json:"firmware_version"`
}

func readPanelFirmwareVersion(
	portName string,
	device string,
) (string, error) {
	mode :=
		&serial.Mode{
			BaudRate: defaultBaudRate,
			DataBits: 8,
			Parity:   serial.NoParity,
			StopBits: serial.OneStopBit,
		}

	port, err :=
		serial.Open(
			portName,
			mode,
		)

	if err != nil {
		return "", fmt.Errorf(
			"open serial port %s: %w",
			portName,
			err,
		)
	}

	defer port.Close()

	infoTopic :=
		fmt.Sprintf(
			"simlinq/devices/%s/info/report",
			device,
		)

	versionChannel :=
		make(
			chan string,
			1,
		)

	readErrorChannel :=
		make(
			chan error,
			1,
		)

	go readPanelInfoMessages(
		port,
		infoTopic,
		versionChannel,
		readErrorChannel,
	)

	err =
		sendMessage(
			port,
			fmt.Sprintf(
				"simlinq/devices/%s/info/request",
				device,
			),
			nil,
		)

	if err != nil {
		return "", fmt.Errorf(
			"send panel info request: %w",
			err,
		)
	}

	timer :=
		time.NewTimer(
			defaultTimeout,
		)

	defer timer.Stop()

	select {
	case firmwareVersion :=
		<-versionChannel:

		return firmwareVersion, nil

	case err :=
		<-readErrorChannel:

		return "", fmt.Errorf(
			"read panel information: %w",
			err,
		)

	case <-timer.C:
		return "", errors.New(
			"timeout waiting for panel information",
		)
	}
}

func readPanelInfoMessages(
	reader io.Reader,
	infoTopic string,
	versionChannel chan<- string,
	readErrorChannel chan<- error,
) {
	scanner :=
		bufio.NewScanner(reader)

	scanner.Buffer(
		make([]byte, 4096),
		64*1024,
	)

	for scanner.Scan() {
		var message receivedMessage

		if json.Unmarshal(
			scanner.Bytes(),
			&message,
		) != nil {

			continue
		}

		if message.Topic != infoTopic {
			continue
		}

		var info panelInfo

		if json.Unmarshal(
			message.Value,
			&info,
		) != nil {

			continue
		}

		if info.FirmwareVersion == "" {
			continue
		}

		versionChannel <- info.FirmwareVersion

		return
	}

	if err := scanner.Err(); err != nil {
		select {
		case readErrorChannel <- err:
		default:
		}
	}
}

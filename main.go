package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

const (
	chunkSize        = 1024
	defaultBaudRate  = 115200
	defaultTimeout   = 10 * time.Second
	discoveryTimeout = 2 * time.Second
)

type receivedMessage struct {
	Topic string          `json:"topic"`
	Value json.RawMessage `json:"value"`
}

type updateStatus struct {
	State          string `json:"state"`
	Active         bool   `json:"active"`
	Message        string `json:"message"`
	CurrentVersion string `json:"current_version"`
	TargetVersion  string `json:"target_version"`
	Received       int64  `json:"received"`
	Size           int64  `json:"size"`
}

type beginValue struct {
	Version string `json:"version"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
}

type chunkValue struct {
	Offset int    `json:"offset"`
	Data   string `json:"data"`
}

type outgoingMessage struct {
	Topic string `json:"topic"`
	Value any    `json:"value,omitempty"`
}

func main() {
	printSplashScreen()

	if err := waitForDirectorToClose(); err != nil {
		fmt.Printf(
			"Director check failed: %v\n",
			err,
		)
		return
	}

	portName := flag.String(
		"port",
		"",
		"optional serial port; detected automatically when omitted",
	)

	firmwarePath := flag.String(
		"file",
		"",
		"optional path to a local firmware.bin",
	)

	version := flag.String(
		"version",
		"",
		"version of the local firmware file",
	)

	device := flag.String(
		"device",
		"parking_brake",
		"Simlinq device topic name",
	)

	flag.Parse()

	if *firmwarePath != "" &&
		*version == "" {

		fmt.Fprintln(
			os.Stderr,
			"-version is required when -file is used",
		)

		flag.Usage()
		os.Exit(2)
	}

	if *firmwarePath == "" &&
		*version != "" {

		fmt.Fprintln(
			os.Stderr,
			"-version can only be used together with -file",
		)

		flag.Usage()
		os.Exit(2)
	}

	selectedPort :=
		*portName

	if selectedPort == "" {
		var err error

		selectedPort, err =
			discoverPanelPort(
				*device,
			)

		if err != nil {
			fmt.Fprintf(
				os.Stderr,
				"\nDiscovery failed: %v\n",
				err,
			)

			os.Exit(1)
		}
	}

	currentVersion, err :=
		readPanelFirmwareVersion(
			selectedPort,
			*device,
		)

	if err != nil {
		fmt.Fprintf(
			os.Stderr,
			"\nFailed to read panel version: %v\n",
			err,
		)

		os.Exit(1)
	}

	fmt.Printf(
		"Installed firmware: %s\n\n",
		currentVersion,
	)

	selectedFirmwarePath :=
		*firmwarePath

	selectedVersion :=
		*version

	cleanup :=
		func() {}

	if selectedFirmwarePath == "" {
		selectedFirmwarePath,
			selectedVersion,
			cleanup,
			err =
			downloadLatestFirmware(
				*device,
				currentVersion,
			)

		if errors.Is(
			err,
			errFirmwareUpToDate,
		) {
			fmt.Println(
				"Panel is already up to date.",
			)

			fmt.Println(
				"No firmware update is required.",
			)

			return
		}

		if errors.Is(
			err,
			errFirmwareUpdateCancelled,
		) {
			fmt.Println(
				"Firmware update cancelled.",
			)

			return
		}

		if err != nil {
			fmt.Fprintf(
				os.Stderr,
				"\nFirmware download failed: %v\n",
				err,
			)

			os.Exit(1)
		}
	}

	defer cleanup()

	if err := run(
		selectedPort,
		selectedFirmwarePath,
		selectedVersion,
		*device,
	); err != nil {
		fmt.Fprintf(
			os.Stderr,
			"\nUpdate failed: %v\n",
			err,
		)

		os.Exit(1)
	}
}

func discoverPanelPort(
	device string,
) (string, error) {
	expectedDeviceID :=
		"simlinq-" +
			strings.ReplaceAll(
				device,
				"_",
				"-",
			)

	fmt.Printf(
		"Searching for %s...\n",
		expectedDeviceID,
	)

	ports, err :=
		enumerator.GetDetailedPortsList()

	if err != nil {
		return "", fmt.Errorf(
			"list serial ports: %w",
			err,
		)
	}

	if len(ports) == 0 {
		return "", errors.New(
			"no serial ports found",
		)
	}

	for _, portDetails := range ports {

		if !portDetails.IsUSB {
			continue
		}

		fmt.Printf(
			"Checking %s...\n",
			portDetails.Name,
		)

		deviceID, probeErr :=
			discoverDeviceOnPort(
				portDetails.Name,
			)

		if probeErr != nil {
			continue
		}

		if deviceID != expectedDeviceID {
			continue
		}

		fmt.Printf(
			"Found %s on %s.\n\n",
			deviceID,
			portDetails.Name,
		)

		return portDetails.Name, nil
	}

	return "", fmt.Errorf(
		"%s not found",
		expectedDeviceID,
	)
}

func discoverDeviceOnPort(
	portName string,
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
		return "", err
	}

	defer port.Close()

	deviceIDChannel :=
		make(
			chan string,
			1,
		)

	readErrorChannel :=
		make(
			chan error,
			1,
		)

	go readDiscoveryMessages(
		port,
		deviceIDChannel,
		readErrorChannel,
	)

	err =
		sendMessage(
			port,
			"simlinq/discovery/request",
			nil,
		)

	if err != nil {
		return "", err
	}

	timer :=
		time.NewTimer(
			discoveryTimeout,
		)

	defer timer.Stop()

	select {
	case deviceID :=
		<-deviceIDChannel:

		return deviceID, nil

	case err :=
		<-readErrorChannel:

		return "", err

	case <-timer.C:
		return "", errors.New(
			"discovery timeout",
		)
	}
}

func readDiscoveryMessages(
	reader io.Reader,
	deviceIDChannel chan<- string,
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

		if message.Topic !=
			"simlinq/discovery/report" {

			continue
		}

		var deviceID string

		if json.Unmarshal(
			message.Value,
			&deviceID,
		) != nil {

			continue
		}

		if deviceID == "" {
			continue
		}

		deviceIDChannel <- deviceID

		return
	}

	if err := scanner.Err(); err != nil {
		select {
		case readErrorChannel <- err:
		default:
		}
	}
}

func run(
	portName string,
	firmwarePath string,
	version string,
	device string,
) error {
	firmware, err :=
		os.ReadFile(firmwarePath)

	if err != nil {
		return fmt.Errorf(
			"read firmware: %w",
			err,
		)
	}

	if len(firmware) == 0 {
		return errors.New(
			"firmware file is empty",
		)
	}

	hash :=
		sha256.Sum256(firmware)

	hashText :=
		hex.EncodeToString(hash[:])

	absoluteFirmwarePath, err :=
		filepath.Abs(firmwarePath)

	if err != nil {
		absoluteFirmwarePath =
			firmwarePath
	}

	fmt.Println("Simlinq Firmware Update")
	fmt.Println()
	fmt.Printf("Device:   %s\n", device)
	fmt.Printf("Port:     %s\n", portName)
	fmt.Printf("Firmware: %s\n", absoluteFirmwarePath)
	fmt.Printf("Version:  %s\n", version)
	fmt.Printf("Size:     %d bytes\n", len(firmware))
	fmt.Printf("SHA-256:  %s\n", hashText)
	fmt.Println()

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
		return fmt.Errorf(
			"open serial port %s: %w",
			portName,
			err,
		)
	}

	defer port.Close()

	statusTopic :=
		fmt.Sprintf(
			"simlinq/devices/%s/update/status/report",
			device,
		)

	statusChannel :=
		make(
			chan updateStatus,
			16,
		)

	readErrorChannel :=
		make(
			chan error,
			1,
		)

	go readStatusMessages(
		port,
		statusTopic,
		statusChannel,
		readErrorChannel,
	)

	baseTopic :=
		fmt.Sprintf(
			"simlinq/devices/%s/update",
			device,
		)

	updateStarted := false

	defer func() {
		if updateStarted {
			_ = sendMessage(
				port,
				baseTopic+"/abort",
				nil,
			)
		}
	}()

	fmt.Println("Starting update...")

	err =
		sendMessage(
			port,
			baseTopic+"/begin",
			beginValue{
				Version: version,
				Size:    len(firmware),
				SHA256:  hashText,
			},
		)

	if err != nil {
		return fmt.Errorf(
			"send update begin: %w",
			err,
		)
	}

	beginStatus, err :=
		waitForStatus(
			statusChannel,
			readErrorChannel,
			defaultTimeout,
			"READY",
			"SEND_CHUNKS",
		)

	if err != nil {
		return err
	}

	if !beginStatus.Active {
		return errors.New(
			"panel did not activate the update",
		)
	}

	updateStarted = true

	fmt.Println("Panel is ready.")
	fmt.Println("Sending firmware...")

	for offset := 0; offset < len(firmware); offset += chunkSize {

		end :=
			offset + chunkSize

		if end > len(firmware) {
			end =
				len(firmware)
		}

		encoded :=
			base64.StdEncoding.EncodeToString(
				firmware[offset:end],
			)

		err =
			sendMessage(
				port,
				baseTopic+"/chunk",
				chunkValue{
					Offset: offset,
					Data:   encoded,
				},
			)

		if err != nil {
			return fmt.Errorf(
				"send chunk at offset %d: %w",
				offset,
				err,
			)
		}

		status, waitErr :=
			waitForStatus(
				statusChannel,
				readErrorChannel,
				defaultTimeout,
				"RECEIVING",
				"CHUNK_ACCEPTED",
			)

		if waitErr != nil {
			return fmt.Errorf(
				"chunk at offset %d: %w",
				offset,
				waitErr,
			)
		}

		expectedReceived :=
			int64(end)

		if status.Received != expectedReceived {
			return fmt.Errorf(
				"unexpected received byte count: got %d, expected %d",
				status.Received,
				expectedReceived,
			)
		}

		percentage :=
			float64(end) /
				float64(len(firmware)) *
				100.0

		fmt.Printf(
			"\rProgress: %6.2f%% (%d/%d bytes)",
			percentage,
			end,
			len(firmware),
		)
	}

	fmt.Println()
	fmt.Println("Firmware transferred.")
	fmt.Println("Validating firmware...")

	err =
		sendMessage(
			port,
			baseTopic+"/end",
			nil,
		)

	if err != nil {
		return fmt.Errorf(
			"send update end: %w",
			err,
		)
	}

	_, err =
		waitForStatus(
			statusChannel,
			readErrorChannel,
			defaultTimeout,
			"COMPLETE",
			"REBOOTING",
		)

	if err != nil {
		return err
	}

	updateStarted = false

	fmt.Println("Firmware accepted.")
	fmt.Println("Panel is rebooting.")
	fmt.Println("Update completed successfully.")

	return nil
}

func sendMessage(
	writer io.Writer,
	topic string,
	value any,
) error {
	message :=
		outgoingMessage{
			Topic: topic,
			Value: value,
		}

	data, err :=
		json.Marshal(message)

	if err != nil {
		return err
	}

	data =
		append(
			data,
			'\n',
		)

	written, err :=
		writer.Write(data)

	if err != nil {
		return err
	}

	if written != len(data) {
		return io.ErrShortWrite
	}

	return nil
}

func readStatusMessages(
	reader io.Reader,
	statusTopic string,
	statusChannel chan<- updateStatus,
	readErrorChannel chan<- error,
) {
	scanner :=
		bufio.NewScanner(reader)

	scanner.Buffer(
		make([]byte, 4096),
		64*1024,
	)

	for scanner.Scan() {
		line :=
			scanner.Bytes()

		var message receivedMessage

		if json.Unmarshal(
			line,
			&message,
		) != nil {

			continue
		}

		if message.Topic != statusTopic {
			continue
		}

		var status updateStatus

		if json.Unmarshal(
			message.Value,
			&status,
		) != nil {

			continue
		}

		statusChannel <- status
	}

	if err := scanner.Err(); err != nil {
		select {
		case readErrorChannel <- err:
		default:
		}
	}
}

func waitForStatus(
	statusChannel <-chan updateStatus,
	readErrorChannel <-chan error,
	timeout time.Duration,
	expectedState string,
	expectedMessage string,
) (updateStatus, error) {
	timer :=
		time.NewTimer(timeout)

	defer timer.Stop()

	for {
		select {
		case status :=
			<-statusChannel:

			if status.State == "ERROR" {
				return status,
					fmt.Errorf(
						"panel reported %s",
						status.Message,
					)
			}

			if status.State == expectedState &&
				status.Message == expectedMessage {

				return status, nil
			}

		case err :=
			<-readErrorChannel:

			return updateStatus{},
				fmt.Errorf(
					"serial read failed: %w",
					err,
				)

		case <-timer.C:
			return updateStatus{},
				fmt.Errorf(
					"timeout waiting for state %s/%s",
					expectedState,
					expectedMessage,
				)
		}
	}
}

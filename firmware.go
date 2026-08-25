package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	firmwareManifestURL = "https://raw.githubusercontent.com/vdsit/simlinq-firmware/main/manifest.json"

	maximumManifestSize = 1024 * 1024
)

type firmwareManifest struct {
	SchemaVersion int                        `json:"schema_version"`
	Panels        map[string]firmwareRelease `json:"panels"`
}

type firmwareRelease struct {
	DeviceID string `json:"device_id"`
	Version  string `json:"version"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

var errFirmwareUpToDate = errors.New(
	"firmware is already up to date",
)

var errFirmwareUpdateCancelled = errors.New(
	"firmware update cancelled",
)

func downloadLatestFirmware(
	device string,
	currentVersion string,
) (
	string,
	string,
	func(),
	error,
) {
	fmt.Println(
		"Downloading firmware manifest...",
	)

	client :=
		&http.Client{
			Timeout: 30 * time.Second,
		}

	manifestData, err :=
		downloadURL(
			client,
			firmwareManifestURL,
			maximumManifestSize,
		)

	if err != nil {
		return "", "", nil,
			fmt.Errorf(
				"download firmware manifest: %w",
				err,
			)
	}

	var manifest firmwareManifest

	if err :=
		json.Unmarshal(
			manifestData,
			&manifest,
		); err != nil {

		return "", "", nil,
			fmt.Errorf(
				"decode firmware manifest: %w",
				err,
			)
	}

	if manifest.SchemaVersion != 1 {
		return "", "", nil,
			fmt.Errorf(
				"unsupported manifest schema version %d",
				manifest.SchemaVersion,
			)
	}

	release, found :=
		manifest.Panels[device]

	if !found {
		return "", "", nil,
			fmt.Errorf(
				"no firmware found for %s",
				device,
			)
	}

	if release.DeviceID == "" ||
		release.Version == "" ||
		release.URL == "" ||
		release.Size <= 0 ||
		len(release.SHA256) != 64 {

		return "", "", nil,
			errors.New(
				"invalid firmware manifest entry",
			)
	}

	expectedDeviceID :=
		"simlinq-" +
			strings.ReplaceAll(
				device,
				"_",
				"-",
			)

	if release.DeviceID != expectedDeviceID {
		return "", "", nil,
			fmt.Errorf(
				"manifest device ID mismatch: got %s, expected %s",
				release.DeviceID,
				expectedDeviceID,
			)
	}

	fmt.Printf(
		"Latest firmware: %s\n",
		release.Version,
	)

	if release.Version ==
		currentVersion {

		return "",
			release.Version,
			func() {},
			errFirmwareUpToDate
	}

	confirmed, err :=
		confirmFirmwareUpdate(
			device,
			currentVersion,
			release.Version,
		)

	if err != nil {
		return "", "", nil,
			err
	}

	if !confirmed {
		return "",
			release.Version,
			func() {},
			errFirmwareUpdateCancelled
	}

	fmt.Println(
		"Downloading firmware...",
	)

	firmware, err :=
		downloadURL(
			client,
			release.URL,
			release.Size+1,
		)

	if err != nil {
		return "", "", nil,
			fmt.Errorf(
				"download firmware: %w",
				err,
			)
	}

	if int64(len(firmware)) != release.Size {
		return "", "", nil,
			fmt.Errorf(
				"firmware size mismatch: got %d, expected %d",
				len(firmware),
				release.Size,
			)
	}

	hash :=
		sha256.Sum256(firmware)

	calculatedSHA256 :=
		hex.EncodeToString(
			hash[:],
		)

	if !strings.EqualFold(
		calculatedSHA256,
		release.SHA256,
	) {
		return "", "", nil,
			fmt.Errorf(
				"firmware SHA-256 mismatch: got %s, expected %s",
				calculatedSHA256,
				release.SHA256,
			)
	}

	temporaryFile, err :=
		os.CreateTemp(
			"",
			"simlinq-"+device+"-*.bin",
		)

	if err != nil {
		return "", "", nil,
			fmt.Errorf(
				"create temporary firmware file: %w",
				err,
			)
	}

	temporaryPath :=
		temporaryFile.Name()

	cleanup :=
		func() {
			_ = os.Remove(
				temporaryPath,
			)
		}

	written, writeErr :=
		temporaryFile.Write(
			firmware,
		)

	closeErr :=
		temporaryFile.Close()

	if writeErr != nil {
		cleanup()

		return "", "", nil,
			fmt.Errorf(
				"write temporary firmware file: %w",
				writeErr,
			)
	}

	if written != len(firmware) {
		cleanup()

		return "", "", nil,
			io.ErrShortWrite
	}

	if closeErr != nil {
		cleanup()

		return "", "", nil,
			fmt.Errorf(
				"close temporary firmware file: %w",
				closeErr,
			)
	}

	fmt.Println(
		"Firmware download verified.",
	)

	fmt.Println()

	return temporaryPath,
		release.Version,
		cleanup,
		nil
}

func downloadURL(
	client *http.Client,
	url string,
	maximumSize int64,
) ([]byte, error) {
	request, err :=
		http.NewRequest(
			http.MethodGet,
			url,
			nil,
		)

	if err != nil {
		return nil, err
	}

	request.Header.Set(
		"User-Agent",
		"simlinq-update",
	)

	response, err :=
		client.Do(request)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode !=
		http.StatusOK {

		return nil,
			fmt.Errorf(
				"HTTP status %s",
				response.Status,
			)
	}

	limitedReader :=
		io.LimitReader(
			response.Body,
			maximumSize+1,
		)

	data, err :=
		io.ReadAll(
			limitedReader,
		)

	if err != nil {
		return nil, err
	}

	if int64(len(data)) >
		maximumSize {

		return nil,
			fmt.Errorf(
				"download exceeds maximum size of %d bytes",
				maximumSize,
			)
	}

	return data, nil
}

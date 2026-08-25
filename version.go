package main

import "fmt"

const updaterName = "Simlinq Panel Updater"

var updaterVersion = "0.1.0"

func printSplashScreen() {
	fmt.Println()
	fmt.Println(updaterName)
	fmt.Printf("Version %s\n", updaterVersion)
	fmt.Println()
}

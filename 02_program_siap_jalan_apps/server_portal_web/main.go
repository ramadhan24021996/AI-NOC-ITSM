package main

import (
	"fmt"
	"os"

	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/server"
)

func main() {
	fmt.Println("====================================================")
	fmt.Println("  AI-NOC-ITSM Portal Server")
	fmt.Println("  Atomic Architecture - Tahap 3")
	fmt.Println("====================================================")

	if err := server.Run(); err != nil {
		fmt.Printf("[FATAL] Portal failed to start: %v\n", err)
		os.Exit(1)
	}
}

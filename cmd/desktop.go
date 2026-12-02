package cmd

import (
	"gmeter/workbenchdesktop"

	"github.com/spf13/cobra"
)

var runDesktop = workbenchdesktop.Run

var desktopCmd = &cobra.Command{
	Use:   "desktop",
	Short: "Open the gmeter desktop app",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runDesktop()
	},
}

package cmd

import (
	"gmeter/desktop"

	"github.com/spf13/cobra"
)

var desktopCmd = &cobra.Command{
	Use:   "desktop",
	Short: "Open the gmeter desktop app",
	RunE: func(cmd *cobra.Command, args []string) error {
		return desktop.Run()
	},
}

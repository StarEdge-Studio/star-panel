package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/server"
	"github.com/staredge-studio/star-panel/internal/service"
)

var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "__internal-list-dir":
			if len(os.Args) < 4 {
				os.Exit(2)
			}
			out, err := service.DumpDirectoryEntriesJSON(os.Args[2], os.Args[3] == "1")
			if err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
				os.Exit(1)
			}
			fmt.Println(out)
			return

		case "reset-auth":
			fs := flag.NewFlagSet("reset-auth", flag.ExitOnError)
			username := fs.String("username", "admin", "Admin username to reset")
			password := fs.String("password", "", "New password to set (optional)")
			dataDir := fs.String("data-dir", "", "Data directory path")
			_ = fs.Parse(os.Args[2:])

			opts := config.ConfigureOptions{}
			if *dataDir != "" {
				opts.DataDir = dataDir
			}
			cfg := config.ConfigureSettings(opts)
			db, err := database.Open(cfg.DataDir)
			if err != nil {
				log.Fatalf("Failed to open database: %v", err)
			}
			defer db.Close()

			if err := db.UpdateSettings(map[string]any{
				"allow_local_login":  true,
				"oidc_auto_redirect": false,
			}); err != nil {
				log.Fatalf("Failed to update settings: %v", err)
			}
			fmt.Println("Re-enabled local password login and disabled OIDC auto-redirect.")
			if *password != "" {
				ok, err := security.UpdateLocalPassword(db, *username, *password)
				if err != nil || !ok {
					fmt.Fprintf(os.Stderr, "User '%s' not found.\n", *username)
					os.Exit(1)
				}
				fmt.Printf("Password updated for user '%s'.\n", *username)
			}
			return

		case "version", "--version", "-v":
			fmt.Printf("star-panel %s (commit %s, built %s)\n", version, commit, buildDate)
			return
		}
	}

	var (
		hostFlag    string
		portFlag    int
		dataDirFlag string
		devCORS     bool
		showVer     bool
	)
	flag.StringVar(&hostFlag, "host", "", "Bind host (default: 0.0.0.0)")
	flag.IntVar(&portFlag, "port", 0, "Bind port (default: 8090)")
	flag.StringVar(&dataDirFlag, "data-dir", "", "Portable data directory (default: <program_dir>/data)")
	flag.BoolVar(&devCORS, "dev-cors", false, "Allow Vite dev server CORS on localhost:5173")
	flag.BoolVar(&showVer, "version", false, "Print version information and exit")
	flag.Parse()

	if showVer {
		fmt.Printf("star-panel %s (commit %s, built %s)\n", version, commit, buildDate)
		return
	}

	opts := config.ConfigureOptions{}
	if hostFlag != "" {
		opts.Host = &hostFlag
	}
	if portFlag > 0 {
		opts.Port = &portFlag
	}
	if dataDirFlag != "" {
		opts.DataDir = &dataDirFlag
	}
	if devCORS {
		opts.DevCORS = &devCORS
	}
	cfg := config.ConfigureSettings(opts)

	db, err := database.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	srv := server.New(db, version)
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	fmt.Printf("✦ Star Panel %s listening on http://%s\n", version, addr)
	fmt.Printf("  Data directory: %s\n", cfg.DataDir)

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("HTTP server error: %v", err)
	case <-sigCh:
		fmt.Println("\nShutting down Star Panel...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx, httpSrv, srv)
	}
}

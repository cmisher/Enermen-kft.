// Command enermen-munkalap is the Enermen work-log web server.
//
//	enermen-munkalap [serve]
//	enermen-munkalap adduser -user NAME [-name "Display Name"] [-admin]
//	enermen-munkalap passwd -user NAME
//	enermen-munkalap backup -to FILE
//
// Configuration comes from the environment (see README.md).
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"enermen-munkalap/internal/server"
	"enermen-munkalap/internal/store"
	"enermen-munkalap/web"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	dbPath := env("ENERMEN_DB", "data/munkalap.db")
	if i := strings.LastIndex(dbPath, "/"); i > 0 {
		os.MkdirAll(dbPath[:i], 0o750)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("adatbázis: %v", err)
	}
	defer st.Close()

	switch cmd {
	case "serve":
		serve(st)
	case "adduser":
		fs := flag.NewFlagSet("adduser", flag.ExitOnError)
		user := fs.String("user", "", "login name")
		name := fs.String("name", "", "display name")
		admin := fs.Bool("admin", false, "administrator")
		fs.Parse(args)
		u, err := st.CreateUser(*user, *name, readPassword(), *admin)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("felhasználó létrehozva: %s (id %d, admin: %v)\n", u.Username, u.ID, u.IsAdmin)
	case "passwd":
		fs := flag.NewFlagSet("passwd", flag.ExitOnError)
		user := fs.String("user", "", "login name")
		fs.Parse(args)
		if err := st.SetPassword(*user, readPassword()); err != nil {
			log.Fatal(err)
		}
		fmt.Println("jelszó módosítva, a munkamenetek lezárva")
	case "backup":
		fs := flag.NewFlagSet("backup", flag.ExitOnError)
		to := fs.String("to", "", "destination file (must not exist)")
		fs.Parse(args)
		if *to == "" {
			log.Fatal("-to szükséges")
		}
		if err := st.Backup(*to); err != nil {
			log.Fatal(err)
		}
		fmt.Println("mentés kész:", *to)
	default:
		log.Fatalf("ismeretlen parancs: %s", cmd)
	}
}

// readPassword takes the password from ENERMEN_PASSWORD or the first stdin line,
// so it never appears in the process list.
func readPassword() string {
	if p := os.Getenv("ENERMEN_PASSWORD"); p != "" {
		return p
	}
	fmt.Fprint(os.Stderr, "Jelszó (min. 8 karakter): ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimRight(line, "\r\n")
}

func serve(st *store.Store) {
	loc, err := time.LoadLocation(env("ENERMEN_TZ", "Europe/Budapest"))
	if err != nil {
		log.Fatalf("időzóna: %v", err)
	}
	if n, _ := st.CountUsers(); n == 0 {
		u, p := os.Getenv("ENERMEN_ADMIN_USER"), os.Getenv("ENERMEN_ADMIN_PASSWORD")
		if u != "" && p != "" {
			if _, err := st.CreateUser(u, u, p, true); err != nil {
				log.Fatalf("admin létrehozása: %v", err)
			}
			log.Printf("első admin felhasználó létrehozva: %s", u)
		} else {
			log.Printf("Nincs felhasználó. Hozz létre egyet: enermen-munkalap adduser -user NÉV -admin")
		}
	}
	sheetGID := int64(0)
	if g := env("ENERMEN_GOOGLE_SHEET_GID", ""); g != "" {
		if n, err := strconv.ParseInt(g, 10, 64); err == nil {
			sheetGID = n
		} else {
			log.Fatalf("ENERMEN_GOOGLE_SHEET_GID: %v", err)
		}
	}
	cfg := server.Config{
		Location:              loc,
		SecureCookie:          env("ENERMEN_SECURE_COOKIE", "") == "1" || env("ENERMEN_SECURE_COOKIE", "") == "true",
		Static:                web.Static(),
		GoogleCredentialsFile: env("ENERMEN_GOOGLE_CREDENTIALS_FILE", ""),
		GoogleSheetID:         env("ENERMEN_GOOGLE_SHEET_ID", ""),
		GoogleSheetGID:        sheetGID,
	}
	srv := server.New(st, cfg)
	addr := env("ENERMEN_ADDR", "127.0.0.1:8080")
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
	if cfg.GoogleCredentialsFile != "" && cfg.GoogleSheetID != "" {
		gid := cfg.GoogleSheetGID
		if gid == 0 {
			gid = 1515227055
		}
		log.Printf("Enermen munkalap: http://%s (db: %s, tz: %s, sheets: %s gid=%d)", addr, env("ENERMEN_DB", "data/munkalap.db"), loc, cfg.GoogleSheetID, gid)
	} else {
		log.Printf("Enermen munkalap: http://%s (db: %s, tz: %s)", addr, env("ENERMEN_DB", "data/munkalap.db"), loc)
	}
	log.Fatal(hs.ListenAndServe())
}

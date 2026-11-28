package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/bwmarrin/discordgo"
)

func main() {
	configPath := flag.String("c", "./config.toml", "Configuration file path")
	flag.Parse()

	cfg, err := LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	db, err := InitDB(cfg.Database.Path)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	go StartSocketServer(cfg.Bridge.SocketPath, db, cfg)

	dg, err := discordgo.New("Bot " + cfg.Discord.Token)
	if err != nil {
		log.Fatalf("Failed to create Discord session: %v", err)
	}
	dg.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers

	var once sync.Once
	dg.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		log.Printf("[DISCORD] Ready! Logged in as: %v#%v", s.State.User.Username, s.State.User.Discriminator)

		// Ready can fire again on reconnect; register exactly once per process.
		once.Do(func() {
			log.Println("[DISCORD] Performing initial command registration...")
			RegisterCommands(s, cfg.Discord.AdminGuildID)
			log.Println("[DISCORD] Initial command registration complete.")
		})
	})

	AddHandlers(dg, db, cfg)

	if err := dg.Open(); err != nil {
		log.Printf("[DISCORD] Failed to open connection: %v", err)
		log.Println("Continuing in local management mode...")
	} else {
		defer dg.Close()
		log.Println("[DISCORD] Bot connected to gateway.")
	}

	log.Println("Bot is now running. Press CTRL-C to exit.")

	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc
}

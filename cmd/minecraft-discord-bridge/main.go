// Command minecraft-discord-bridge links a Discord guild to a Minecraft
// server: slash commands for guild admins, a local JSON management socket
// for the operator.
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/bot"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/mgmt"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

func main() {
	configPath := flag.String("c", "./config.toml", "Configuration file path")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer st.Close()

	eng := engine.New(cfg, st)

	mgmtServer := &mgmt.Server{
		SocketPath:  cfg.Bridge.SocketPath,
		AllowedUIDs: cfg.Bridge.SocketAllowedUIDs,
		Engine:      eng,
	}
	go func() {
		if err := mgmtServer.ListenAndServe(); err != nil {
			log.Fatalf("management socket: %v", err)
		}
	}()

	dg, err := discordgo.New("Bot " + cfg.Discord.Token)
	if err != nil {
		log.Fatalf("failed to create Discord session: %v", err)
	}
	dg.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers

	b := &bot.Bot{Engine: eng, AdminGuildID: cfg.Discord.AdminGuildID}

	// Ready can fire again on reconnect; register exactly once per process.
	var once sync.Once
	dg.AddHandler(func(s *discordgo.Session, _ *discordgo.Ready) {
		log.Printf("[bot] ready, logged in as %s#%s", s.State.User.Username, s.State.User.Discriminator)
		once.Do(func() {
			log.Println("[bot] performing initial command registration...")
			b.RegisterCommands(s)
			log.Println("[bot] initial command registration complete.")
		})
	})

	b.AddHandlers(dg)

	if err := dg.Open(); err != nil {
		log.Printf("[bot] failed to open connection: %v", err)
		log.Println("continuing in local management mode...")
	} else {
		defer dg.Close()
		log.Println("[bot] connected to gateway.")
	}

	log.Println("bridge is now running, press CTRL-C to exit")

	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc
}

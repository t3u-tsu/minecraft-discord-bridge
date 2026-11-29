// Package engine implements the bridge's domain logic: invitations, guild
// links, and whitelist operations on Minecraft servers.
package engine

import (
	"fmt"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/rcon"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

type Engine struct {
	cfg   *config.Config
	store *store.Store
}

func New(cfg *config.Config, st *store.Store) *Engine {
	return &Engine{cfg: cfg, store: st}
}

// rconConn is the subset of *rcon.Client the engine needs; dial is a
// variable so tests can substitute a recording fake.
type rconConn interface {
	Execute(command string) (string, error)
	Close() error
}

var dial = func(srv config.Server) (rconConn, error) {
	return rcon.Dial(srv.Network, srv.Address, srv.Password)
}

func (e *Engine) ServerNames() []string {
	names := make([]string, 0, len(e.cfg.Servers))
	for name := range e.cfg.Servers {
		names = append(names, name)
	}
	return names
}

func (e *Engine) server(name string) (config.Server, error) {
	srv, ok := e.cfg.Servers[name]
	if !ok {
		return config.Server{}, fmt.Errorf("server '%s' not found", name)
	}
	return srv, nil
}

func (e *Engine) rconExecute(srv config.Server, command string) (string, error) {
	conn, err := dial(srv)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.Execute(command)
}

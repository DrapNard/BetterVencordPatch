//go:build cli

package main

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	path "path/filepath"
	"strconv"
	"strings"
)

var (
	home string
	linuxDiscordDirs = []string{
		"/usr/share",
		"/usr/lib64",
		"/opt",
		path.Join(os.Getenv("HOME"), ".local/share"),
		path.Join(os.Getenv("HOME"), ".dvm"),
		"/var/lib/flatpak/app",
		path.Join(os.Getenv("HOME"), ".local/share/flatpak/app"),
	}
	linuxDiscordNames = []string{
		"discord",
		"discordptb",
		"discordcanary",
		"discorddevelopment",
		"Discord",
		"DiscordPTB",
		"DiscordCanary",
		"DiscordDevelopment",
		"com.discordapp.Discord",
		"com.discordapp.DiscordPTB",
		"com.discordapp.DiscordCanary",
	}
)

func init() {
	if runtime := os.Getenv("GOOS"); runtime != "" && runtime != "linux" {
		return
	}

	sudoUser := os.Getenv("SUDO_USER")
	if sudoUser == "" {
		sudoUser = os.Getenv("DOAS_USER")
		if sudoUser != "" {
			_ = os.Setenv("SUDO_USER", sudoUser)
		}
	}

	if sudoUser != "" {
		if sudoUser == "root" {
			panic("VencordInstaller must not be run as the root user")
		}
		u, err := user.Lookup(sudoUser)
		if err == nil {
			_ = os.Setenv("HOME", u.HomeDir)
		}
	} else if os.Getuid() == 0 {
		panic("VencordInstaller was run as root without SUDO_USER/DOAS_USER")
	}

	home = os.Getenv("HOME")
	linuxDiscordDirs = []string{
		"/usr/share",
		"/usr/lib64",
		"/opt",
		path.Join(home, ".local/share"),
		path.Join(home, ".dvm"),
		"/var/lib/flatpak/app",
		path.Join(home, ".local/share/flatpak/app"),
	}
}

func containsString(arr []string, target string) bool {
	for _, item := range arr {
		if item == target {
			return true
		}
	}
	return false
}

func parseDiscordNew(p, branch string, isFlatpak bool) *DiscordInstall {
	entries, err := os.ReadDir(p)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			Log.Warn("Error during readdir "+p+":", err)
		}
		return nil
	}

	isPatched := false
	appPath := ""
	for _, dir := range entries {
		if dir.IsDir() && strings.HasPrefix(dir.Name(), "app-") {
			resources := path.Join(p, dir.Name(), "resources")
			if !ExistsFile(resources) {
				continue
			}
			app := path.Join(resources, "app")
			if app > appPath {
				appPath = app
				isPatched = ExistsFile(path.Join(resources, "_app.asar"))
			}
		}
	}

	if appPath == "" {
		return nil
	}

	if branch == "" {
		branch = GetBranch(p)
	}

	return &DiscordInstall{
		path:             p,
		branch:           branch,
		appPath:          appPath,
		isPatched:        isPatched,
		isFlatpak:        isFlatpak,
		isSystemElectron: false,
	}
}

func ParseDiscord(p, _ string) *DiscordInstall {
	name := path.Base(p)

	needsFlatpakResolve := strings.Contains(p, "/flatpak/") && !strings.Contains(p, "/current/active/files/")
	if needsFlatpakResolve {
		discordName := strings.ToLower(name[len("com.discordapp."):])
		if discordName != "discord" {
			discordName = discordName[:7] + "-" + discordName[7:]
		}
		p = path.Join(p, "current/active/files", discordName)
	}

	resources := path.Join(p, "resources")
	appPath := path.Join(resources, "app")
	isPatched := false
	isSystemElectron := false

	if ExistsFile(resources) {
		isPatched = ExistsFile(path.Join(resources, "_app.asar"))
	} else if ExistsFile(path.Join(p, "app.asar")) {
		isSystemElectron = true
		appPath = path.Join(p, "app")
		isPatched = ExistsFile(path.Join(p, "_app.asar.unpacked"))
	} else {
		return nil
	}

	return &DiscordInstall{
		path:             p,
		branch:           GetBranch(name),
		appPath:          appPath,
		isPatched:        isPatched,
		isFlatpak:        needsFlatpakResolve,
		isSystemElectron: isSystemElectron,
	}
}

func FindDiscords() []any {
	var discords []any
	for _, dir := range linuxDiscordDirs {
		children, err := os.ReadDir(dir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				Log.Warn("Error during readdir "+dir+":", err)
			}
			continue
		}

		for _, child := range children {
			name := child.Name()
			if !child.IsDir() || !containsString(linuxDiscordNames, name) {
				continue
			}

			discordDir := path.Join(dir, name)
			if discord := ParseDiscord(discordDir, ""); discord != nil {
				Log.Debug("Found Discord install at ", discordDir)
				discords = append(discords, discord)
			}
		}
	}

	for _, name := range []string{"discord", "discordcanary", "discordptb"} {
		discordDir := path.Join(home, ".config", name)
		if !ExistsFile(discordDir) {
			continue
		}
		if discord := parseDiscordNew(discordDir, GetBranch(name), false); discord != nil {
			Log.Debug("Found Discord install at ", discordDir)
			discords = append(discords, discord)
		}
	}

	for _, name := range []string{"Discord", "DiscordCanary", "DiscordPTB"} {
		discordDir := path.Join(home, ".var/app", "com.discordapp."+name, "config/discord")
		if !ExistsFile(discordDir) {
			continue
		}
		if discord := parseDiscordNew(discordDir, GetBranch(name), true); discord != nil {
			Log.Debug("Found Discord install at ", discordDir)
			discords = append(discords, discord)
		}
	}

	return discords
}

func PreparePatch(_ *DiscordInstall) {}

func FixOwnership(p string) error {
	if os.Geteuid() != 0 {
		return nil
	}

	sudoUser := os.Getenv("SUDO_USER")
	if sudoUser == "" {
		return nil
	}

	u, err := user.Lookup(sudoUser)
	if err != nil {
		return err
	}

	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	return path.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err == nil {
			return os.Chown(path, uid, gid)
		}
		return err
	})
}

func CheckScuffedInstall() bool {
	return false
}

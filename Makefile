# Repo-root targets.

BINARY := examples/cli/cli
APP := examples/gui/macos
DESKTOP_APP = $(HOME)/Desktop/Toroid.app

.PHONY: cli macos

# cli — build the smallest CLI binary from examples/cli and report its size
# plus the delta from the previously built binary (the current ./cli if present).
cli:
	@prev=0; [ -f $(BINARY) ] && prev=$$(stat -f%z "$(BINARY)" 2>/dev/null || stat -c%s "$(BINARY)" 2>/dev/null); \
	go build -ldflags "-s -w" -trimpath -o $(BINARY) ./examples/cli; \
	new=$$(stat -f%z "$(BINARY)" 2>/dev/null || stat -c%s "$(BINARY)" 2>/dev/null); \
	hr() { n=$$1; if [ $$n -ge 1048576 ]; then echo "$$((n / 1048576)).$$(( (n % 1048576) / 104857 ))MiB"; elif [ $$n -ge 1024 ]; then echo "$$((n / 1024))KiB"; else echo "$${n}B"; fi; }; \
	echo "new cli: $$(hr $$new) ($$new bytes)"; \
	if [ $$prev -gt 0 ]; then \
		delta=$$((new - prev)); \
		if [ $$delta -ge 0 ]; then \
			echo "delta: +$$(hr $$delta) (+$$delta bytes) vs previous $(BINARY)"; \
		else \
			echo "delta: -$$(hr $$((0 - delta))) ($$delta bytes) vs previous $(BINARY)"; \
		fi; \
	else \
		echo "delta: none (no previous $(BINARY) to compare)"; \
	fi

# macos — build the native GUI app and install it as Toroid.app on the Desktop.
# The Go backend is bundled inside the .app so the bundle is self-contained.
macos:
	@cd $(APP) && swift build -c release
	@rm -rf $(DESKTOP_APP)
	@mkdir -p $(DESKTOP_APP)/Contents/MacOS
	@cp $(APP)/.build/release/ToroidApp $(DESKTOP_APP)/Contents/MacOS/ToroidApp
	@CGO_ENABLED=0 go build -trimpath -o $(DESKTOP_APP)/Contents/MacOS/toroid-backend ./examples/gui/backend
	@printf '<?xml version="1.0" encoding="UTF-8"?>\n<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">\n<plist version="1.0">\n<dict>\n\t<key>CFBundleExecutable</key>\n\t<string>ToroidApp</string>\n\t<key>CFBundleIdentifier</key>\n\t<string>com.toroid.gui</string>\n\t<key>CFBundleName</key>\n\t<string>Toroid</string>\n\t<key>CFBundlePackageType</key>\n\t<string>APPL</string>\n\t<key>CFBundleShortVersionString</key>\n\t<string>0.1</string>\n</dict>\n</plist>\n' > $(DESKTOP_APP)/Contents/Info.plist
	@echo "Toroid.app installed on the Desktop (unsigned — Gatekeeper may ask once)."

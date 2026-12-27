# Repo-root targets.

BINARY := examples/cli/cli

.PHONY: cli install-skills

SKILLS_SRC  := $(CURDIR)/skills
SKILLS_DEST ?= $(HOME)/.agents/skills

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

# install-skills — link every skills/<name>/SKILL.md into ~/.agents/skills/<name>/
# so Toroid (and any other harness that reads ~/.agents/skills) discovers them.
# The destination directory is real and only SKILL.md is a symlink: skill
# discovery does not follow a symlinked directory. Override with SKILLS_DEST=<dir>.
install-skills:
	@for src in $(SKILLS_SRC)/*/SKILL.md; do \
		[ -f "$$src" ] || continue; \
		name=$$(basename "$$(dirname "$$src")"); \
		dest="$(SKILLS_DEST)/$$name/SKILL.md"; \
		if [ -e "$$dest" ] && [ ! -L "$$dest" ]; then \
			echo "skip $$name: $$dest exists and is not a symlink"; \
			continue; \
		fi; \
		mkdir -p "$(SKILLS_DEST)/$$name"; \
		ln -sfn "$$src" "$$dest"; \
		echo "linked $$name -> $$dest"; \
	done

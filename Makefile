.PHONY: help check test lint

help:
	@printf '%s\n' \
	  'make check   Lint install.sh and run the tests' \
	  'make test    Run the tests' \
	  'make lint    Run shellcheck on install.sh'

check: lint test

test:
	python3 -m unittest discover -s tests -v

lint:
	shellcheck -s sh install.sh

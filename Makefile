# Shortcuts for ./run.sh (Go if installed, otherwise Docker).
.PHONY: demo demo-buggy smoke mock steve steve-down scenarios test build

demo:
	@bash ./run.sh demo
demo-buggy:
	@bash ./run.sh demo --buggy
smoke:
	@bash ./run.sh smoke
mock:
	@bash ./run.sh mock
steve:
	@bash ./run.sh steve
steve-down:
	@bash ./run.sh steve-down
scenarios:
	@bash ./run.sh evtest scenarios
test:
	@bash ./run.sh test
build:
	@bash ./run.sh build

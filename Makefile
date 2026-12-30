export STRATUX_HOME := /opt/stratux/
export DEBPKG_BASE := /tmp/dpkg-stratux/stratux
export DEBPKG_HOME := /tmp/dpkg-stratux/stratux/opt/stratux
VERSIONSTR := $(shell ./scripts/getversion.sh)
ARCH = $(shell ./scripts/getarch.sh)

# Build identification: the exact commit, suffixed "-dirty" when any tracked file
# differs from it (submodules are pinned by commit and their build outputs ignored).
# Shown in /getStatus (Build), the log, and the RB-01 OTA screen.
GITSHA := $(shell git rev-parse HEAD)
GITDIRTY := $(shell git diff --quiet --ignore-submodules=all HEAD -- 2>/dev/null || echo -dirty)
LFLAGS=-X main.stratuxVersion=$(VERSIONSTR) -X main.stratuxBuild=$(GITSHA)$(GITDIRTY)
BUILDINFO=-ldflags "$(LFLAGS)"
BUILDINFO_STATIC=-ldflags "-extldflags -static $(LFLAGS)"
PLATFORMDEPENDENT=fancontrol

# RB Simulator build (github.com/xiaprojects/rbsimulator): the same daemon plus the
# simulator input in main/siminput*.go (//go:build rbsim). A bench/simulator binary,
# never for an aircraft, so it is in none of all, dpkg or check. The "-SIM" suffix
# has no 'r' or 'b', so the GDL90 version parse in gen_gdl90.go reads it as before.
SIM_LFLAGS=-X main.stratuxVersion=$(VERSIONSTR)-SIM -X main.stratuxBuild=$(GITSHA)$(GITDIRTY)
BUILDINFO_SIM=-tags rbsim -ldflags "$(SIM_LFLAGS)"

ifeq ($(debug),true)
	BUILDINFO := -gcflags '-N -l' $(BUILDINFO)
	BUILDINFO_SIM := -gcflags '-N -l' $(BUILDINFO_SIM)
endif

ifeq ($(ARCH),arm64)
	OGN_RX_BINARY=ogn/ogn-rx-eu_aarch64
else ifeq ($(ARCH),amd64)
	OGN_RX_BINARY=ogn/ogn-rx-eu_x86
else
	OGN_RX_BINARY=ogn/ogn-rx-eu_arm
endif

all: libdump978.so xdump1090 xrtlais stratuxrun $(PLATFORMDEPENDENT)

stratuxrun: main/*.go main/rbcmd_catalogue.json common/*.go earthfield/*.go earthfield/WMM.COF libdump978.so
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go build $(BUILDINFO) -o stratuxrun ./main/

fancontrol: fancontrol_main/*.go common/*.go
	go build $(BUILDINFO) -o fancontrol -p 4 ./fancontrol_main/

stratuxrun-sim: main/*.go main/rbcmd_catalogue.json common/*.go earthfield/*.go earthfield/WMM.COF libdump978.so
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go build $(BUILDINFO_SIM) -o stratuxrun-sim ./main/

xdump1090:
	cd dump1090 && make BLADERF=no

libdump978.so: dump978/*.c dump978/*.h
	cd dump978 && make lib

xrtlais:
	cd rtl-ais && sed -i 's/^LDFLAGS+=-lpthread.*/LDFLAGS+=-lpthread -lm -lrtlsdr -L \/usr\/lib\//' Makefile && make


.PHONY: test
test:
	make -C test

# Static analysis and unit tests. This is the CI gate (.github/workflows/ci.yml);
# see docs/certification/roadmap.md, Steps 1-2. GOPKGS deliberately excludes
# ./test/, which is a directory of independent package-main tools.
GOPKGS = ./main/ ./common/ ./earthfield/ ./quorum/ ./uatparse/ ./sensors/... ./godump978/ ./fancontrol_main/
.PHONY: check
check: libdump978.so
	@unformatted="$$(gofmt -l common earthfield quorum uatparse godump978 sensors)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt: files need formatting:"; echo "$$unformatted"; exit 1; fi
	# -stdmethods=false: the embd I2CBus interface this project implements declares
	# ReadByte(addr byte)/WriteByte(addr, value byte), which collide with the stdlib
	# io.ByteReader/io.ByteWriter signatures that the stdmethods analyser enforces.
	# The signatures are forced by the dependency, so the finding is accepted, not fixed.
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go vet -stdmethods=false $(GOPKGS)
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go test $(GOPKGS)
	./scripts/provenance.sh --verify docs/certification/provenance.md
	./scripts/trace.py --check

# Tests under the race detector, a CI step of its own: the copy of the situation for the
# displays (#313). Only these: other tests of main/ still report races.
.PHONY: check-race
check-race: libdump978.so
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go test -race -run '^TestSituation' ./main/

# The simulator build's gate: vet and test main/ with the rbsim tag on, so the
# simulator files are checked together with the daemon code they plug into.
# Not part of check: CI builds and tests the flight daemon only.
.PHONY: check-sim
check-sim: libdump978.so
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go vet -stdmethods=false -tags rbsim ./main/
	LIBRARY_PATH=$(CURDIR) CGO_CFLAGS_ALLOW="-L$(CURDIR)" go test -tags rbsim ./main/

www:
	make -C web

ogn/ddb.json:
	cd ogn && ./fetch_ddb.sh

optinstall: www ogn/ddb.json
	mkdir -p $(STRATUX_HOME)/bin
	mkdir -p $(STRATUX_HOME)/www
	mkdir -p $(STRATUX_HOME)/ogn
	mkdir -p $(STRATUX_HOME)/softrf
	mkdir -p $(STRATUX_HOME)/cfg
	mkdir -p $(STRATUX_HOME)/lib
	mkdir -p $(STRATUX_HOME)/mapdata
	chmod a+rwx $(STRATUX_HOME)/mapdata # so users can upload their stuff as user pi

	# binaries
	cp -f stratuxrun $(STRATUX_HOME)/bin/
	cp -f fancontrol $(STRATUX_HOME)/bin/
	cp -f dump1090/dump1090 $(STRATUX_HOME)/bin
	cp -f rtl-ais/rtl_ais $(STRATUX_HOME)/bin
	cp -f $(OGN_RX_BINARY) $(STRATUX_HOME)/bin/ogn-rx-eu
	chmod +x $(STRATUX_HOME)/bin/*

	# Libs
	cp -f libdump978.so $(STRATUX_HOME)/lib/

	# map data
	cp -ru mapdata/* $(STRATUX_HOME)/mapdata/

	# OGN stuff
	cp -f ogn/ddb.json ogn/*ogn-tracker-bin-*.zip ogn/install-ogntracker-firmware-pi.sh ogn/fetch_ddb.sh $(STRATUX_HOME)/ogn
	cp -f softrf/*.zip softrf/*.sh $(STRATUX_HOME)/softrf

	# Scripts
	cp debian/stratux-pre-start.sh $(STRATUX_HOME)/bin/stratux-pre-start.sh
	chmod 744 $(STRATUX_HOME)/bin/stratux-pre-start.sh
	cp -f debian/stratux-wifi.sh $(STRATUX_HOME)/bin/
	cp -f debian/sdr-tool.sh $(STRATUX_HOME)/bin/
	cp -f debian/rb-internet-passthrough.sh $(STRATUX_HOME)/bin/
	chmod 755 $(STRATUX_HOME)/bin/*

	# Config templates
	cp -f debian/stratux-dnsmasq.conf.template $(STRATUX_HOME)/cfg/
	cp -f debian/interfaces.template $(STRATUX_HOME)/cfg/
	cp -f debian/wpa_supplicant.conf.template $(STRATUX_HOME)/cfg/
	cp -f debian/wpa_supplicant_ap.conf.template $(STRATUX_HOME)/cfg/


install: dpkg
	dpkg -i stratux-$(VERSIONSTR)-$(ARCH).deb

#
# Debian package related targets below
#

.PHONY: prep_dpkg
prep_dpkg:
	rm -rf $(DEBPKG_BASE)
	mkdir -p $(DEBPKG_BASE)
	mkdir $(DEBPKG_BASE)/DEBIAN

.PHONY: wwwdpkg
wwwdpkg: STRATUX_HOME=$(DEBPKG_HOME)
wwwdpkg:
	make -C web

.PHONY: optinstall_dpkg

optinstall_dpkg:  STRATUX_HOME=$(DEBPKG_HOME)
optinstall_dpkg: optinstall

dpkg: all prep_dpkg wwwdpkg ogn/ddb.json optinstall_dpkg
	# Copy the control script to DEBIAN directory
	cp -f debian/control.dpkg $(DEBPKG_BASE)/DEBIAN/control
	# Copy the configuration  file list to DEBIAN directory
	cp -f debian/conffiles.dpkg $(DEBPKG_BASE)/DEBIAN/conffiles
	# Copy the preinstall script to DEBIAN directory
	cp -f debian/preinst.dpkg $(DEBPKG_BASE)/DEBIAN/preinst
	# Copy the preinstall script to DEBIAN directory
	cp -f debian/postinst.dpkg $(DEBPKG_BASE)/DEBIAN/postinst
	# Copy the preremoval script to DEBIAN directory
	cp -f debian/prerm.dpkg $(DEBPKG_BASE)/DEBIAN/prerm
	# Create the directories inside of the dpkg environment
	mkdir -p $(DEBPKG_BASE)/etc/udev/rules.d/
	mkdir -p $(DEBPKG_BASE)/lib/systemd/system/
	# Copy the udev rules to the dpkg environment
	cp -f debian/10-stratux.rules $(DEBPKG_BASE)/etc/udev/rules.d/10-stratux.rules
	cp -f debian/99-uavionix.rules $(DEBPKG_BASE)/etc/udev/rules.d/99-uavionix.rules
	cp -f debian/99-pong.rules $(DEBPKG_BASE)/etc/udev/rules.d/99-pong.rules
	# Copy the systemd scripts to the dpkg environment
	cp debian/stratux.service $(DEBPKG_BASE)/lib/systemd/system/stratux.service
	chmod 644 $(DEBPKG_BASE)/lib/systemd/system/stratux.service
	cp debian/stratux_fancontrol.service $(DEBPKG_BASE)/lib/systemd/system
	chmod 644 $(DEBPKG_BASE)/lib/systemd/system/stratux_fancontrol.service
	#ln -s $(DEBPKG_BASE)/lib/systemd/system/stratux.service $(DEBPKG_BASE)/etc/systemd/system/multi-user.target.wants/stratux.service
	# Set up the versioning inside of the dpkg system. This puts the version number inside of the config file
	sed -i 's/VERSION/$(VERSIONSTR)/g' $(DEBPKG_BASE)/DEBIAN/control
	# set up the arch inside of the dpkg System. We have to use a script because x86_64 is arm64, aarch64 is arm64, etc.
	sed -i 's/ARCH/$(ARCH)/g' $(DEBPKG_BASE)/DEBIAN/control
	# Set permissions of the scripts for dpkg
	chmod 755 $(DEBPKG_BASE)/DEBIAN/control
	chmod 755 $(DEBPKG_BASE)/DEBIAN/preinst
	chmod 755 $(DEBPKG_BASE)/DEBIAN/postinst
	chmod 755 $(DEBPKG_BASE)/DEBIAN/prerm
	# Create the default US settings for the config default
	echo '{"UAT_Enabled": true,"OGN_Enabled": false,"DeveloperMode": false}' > $(DEBPKG_HOME)/cfg/stratux.conf.default
	# Create the debian package
	dpkg-deb -b $(DEBPKG_BASE)
	# Rename the file and move it to the base directory. Include the arch in the name
	mv -f $(DEBPKG_BASE)/../stratux.deb ./stratux-$(VERSIONSTR)-$(ARCH).deb

clean:
	rm -f stratuxrun stratuxrun-sim libdump978.so fancontrol ahrs_approx *.deb
	cd dump1090 && make clean
	cd dump978 && make clean
	cd rtl-ais && make clean


# docker targets for ease of use
#
# NOTE: 'clean' works outside of docker
dall:
	./docker_run.sh "cd data && make all"

ddpkg:
	./docker_run.sh "cd data && make dpkg"

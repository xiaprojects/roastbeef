/**
 * This file is part of RB.
 *
 * Copyright (C) 2024 XIAPROJECTS SRL
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published
 * by the Free Software Foundation, version 3.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.

 * This source is part of the project RB:
 * 01 -> Display with Synthetic vision, Autopilot and ADSB
 * 02 -> Display with SixPack
 * 03 -> Display with Autopilot, ADSB, Radio, Flight Computer
 * 04 -> Display with EMS: Engine monitoring system
 * 05 -> Display with Stratux BLE Traffic
 * 06 -> Display with Android 6.25" 7" 8" 10" 10.2"
 *
 * Community edition will be free for all builders and personal use as defined by the licensing model
 * Dual licensing for commercial agreement is available
 * Please join Discord community
 *
 */
var app = angular.module('bobby', ['ui.router', 'mobile-angular-ui', 'appControllers']);

var URL_EMS_SETTINGS_GET = URL_HOST_PROTOCOL + URL_HOST_BASE + "/settings/ems.json";
var URL_ADDONS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/addons";
// The soft key menu returns to the root level by itself after this time without a press
const SOFTKEY_MENU_SECONDS = 10;

var appControllers = angular.module('appControllers', []);

app.config(function ($stateProvider, $urlRouterProvider, $controllerProvider) {
  app.registerController = function (name, constructor) {
    $controllerProvider.register(name, constructor);
  };
	$stateProvider
		.state('home', {
			url: '/',
			templateUrl: globalInterfaceSettings.HomePage,
			controller: globalInterfaceSettings.HomePageController,
			reloadOnSearch: false
		})
		.state('speed', {
			url: '/speed',
			templateUrl: 'plates/speed.html',
			controller: 'SixPackInstrumentSpeed',
			reloadOnSearch: false
		})
		.state('attitude', {
			url: '/attitude',
			templateUrl: 'plates/attitude.html',
			controller: 'SixPackInstrumentAttitude',
			reloadOnSearch: false
		})
		.state('altimeter', {
			url: '/altimeter',
			templateUrl: 'plates/altimeter.html',
			controller: 'SixPackInstrumentAltimeter',
			reloadOnSearch: false
		})
		.state('turnslip', {
			url: '/turnslip',
			templateUrl: 'plates/turnslip.html',
			controller: 'SixPackInstrumentTurnslip',
			reloadOnSearch: false
		})
		.state('heading', {
			url: '/heading',
			templateUrl: 'plates/heading.html',
			controller: 'SixPackInstrumentHeading',
			reloadOnSearch: false
		})
		.state('autopilot', {
			url: '/autopilot',
			templateUrl: 'plates/autopilot.html',
			controller: 'AutopilotCtrl',
			reloadOnSearch: false
		})
		.state('ota', {
			url: '/ota',
			templateUrl: 'plates/ota.html',
			controller: 'OtaCtrl',
			reloadOnSearch: false
		})		
		.state('addons', {
			url: '/addons',
			templateUrl: 'plates/addons.html',
			controller: 'AddonsCtrl',
			reloadOnSearch: false
		})
		.state('charts', {
			url: '/charts',
			templateUrl: 'plates/charts.html',
			controller: 'ChartsCtrl',
			reloadOnSearch: false
		})
		.state('checklist', {
			url: '/checklist',
			templateUrl: 'plates/checklist.html',
			controller: 'CheckCtrl',
			reloadOnSearch: false
		})
		.state('camera', {
			url: '/camera',
			templateUrl: 'plates/camera.html',
			controller: 'CameraCtrl',
			reloadOnSearch: false
		})
		.state('variometer', {
			url: '/variometer',
			templateUrl: 'plates/variometer.html',
			controller: 'SixPackInstrumentVariometer',
			reloadOnSearch: false
		})
		.state('gmetergauge', {
			url: '/gmetergauge',
			templateUrl: 'plates/gmetergauge.html',
			controller: 'SixPackInstrumentGmetergauge',
			reloadOnSearch: false
		})
		.state('radio', {
			url: '/radio',
			templateUrl: 'plates/radio.html',
			controller: 'RadioCtrl',
			reloadOnSearch: false
		})
		.state('radar', {
			url: '/radar',
			templateUrl: 'plates/radar.html',
			controller: 'RadarCtrl',
			reloadOnSearch: false
		})
		.state('synthview', {
			url: '/synthview',
			templateUrl: 'plates/synthview.html',
			controller: 'SynthViewCtrl',
			reloadOnSearch: false
		})
		.state('airfields', {
			url: '/airfields',
			templateUrl: 'plates/airfields.html',
			controller: 'AirfieldsCtrl',
			reloadOnSearch: false
		})
		.state('hsi', {
			url: '/hsi',
			templateUrl: 'plates/hsi.html',
			controller: 'HSICtrl',
			reloadOnSearch: false
		})
		.state('logbook', {
			url: '/logbook',
			templateUrl: 'plates/logbook.html',
			controller: 'LogbookCtrl',
			reloadOnSearch: false
		})
		.state('timers', {
			url: '/timers',
			templateUrl: 'plates/timers.html',
			controller: 'TimersCtrl',
			reloadOnSearch: false
		})
		.state('alerts', {
			url: '/alerts',
			templateUrl: 'plates/alerts.html',
			controller: 'AlertsCtrl',
			reloadOnSearch: false
		})
		.state('switchboard', {
			url: '/switchboard',
			templateUrl: 'plates/switchboard.html',
			controller: 'SwitchboardCtrl',
			reloadOnSearch: false
		})
		.state('map', {
			url: '/map',
			templateUrl: 'plates/map.html',
			controller: 'MapCtrl',
			reloadOnSearch: false
		})
		.state('emsegt', {
			url: '/emsegt',
			templateUrl: 'plates/emsegt.html',
			controller: 'EmsegtCtrl',
			reloadOnSearch: false
		})
		.state('ems', {
			url: '/ems',
			templateUrl: 'plates/ems.html',
			controller: 'EMSCtrl',
			reloadOnSearch: false
		})
		.state('sixpack', {
			url: '/sixpack',
			templateUrl: 'plates/sixpack.html',
			controller: 'SixPackInstrumentSixpack',
			reloadOnSearch: false
		})
		.state('aircraft', {
			url: '/aircraft',
			templateUrl: 'plates/aircraft.html',
			controller: 'AircraftCtrl',
			reloadOnSearch: false
		})
		.state('resources', {
			url: '/resources',
			templateUrl: 'plates/resources.html',
			controller: 'ResourcesCtrl',
			reloadOnSearch: false
		})
		.state('voice', {
			url: '/voice',
			templateUrl: 'plates/voice.html',
			controller: 'VoiceCtrl',
			reloadOnSearch: false
		})
		;
	fetch(URL_ADDONS)
		.then(function (response) {
			if (!response.ok) {
				throw new Error('HTTP error ' + response.status);
			}
			return response.json();
		}).then(function (addons) {
			addons.forEach(element => {
			// Addons CSS Themes
			var link = document.createElement('link');
			link.setAttribute('rel', 'stylesheet');
			link.setAttribute('href', element.html.replace(/\.[^.]+$/, '.css'));
			document.head.appendChild(link);

			var s = document.createElement('script');
			s.src = element.js;
			document.head.appendChild(s);
			s.onload = () => {
				$stateProvider.state(element.name, {
					url: element.hash,
					templateUrl: element.html,
					controller: element.controller,
					reloadOnSearch: false
				});
				app.registerController(element.controller, window[element.controller]);
				console.log("Addon loaded: "+ element.controller);
			}
			});
		})
		.catch(function (error) {
			console.error(error);
		});
	
	$urlRouterProvider.otherwise('/');
});

app.controller('MainCtrl', function ($scope, $http, $state, $timeout) {
	if (true) {
		if (($scope.keypad === undefined) || ($scope.keypad === null)) {
			$scope.keypad = new KeypadService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.autopilot === undefined) || ($scope.autopilot === null)) {
			$scope.autopilot = new AutopilotService($scope, $http);
		}
	}
	if (true) {
		if (($scope.alerts === undefined) || ($scope.alerts === null)) {
			$scope.alerts = new AlertsService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.timersService === undefined) || ($scope.timersService === null)) {
			$scope.timersService = new TimersService($scope, $http);
		}
	}
	if (true) {
		if (($scope.situationService === undefined) || ($scope.situationService === null)) {
			$scope.situationService = new SituationService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.trafficService === undefined) || ($scope.trafficService === null)) {
			$scope.trafficService = new TrafficService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.radarService === undefined) || ($scope.radarService === null)) {
			$scope.radarService = new RadarService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.emsService === undefined) || ($scope.emsService === null)) {
			$scope.emsService = new EMSService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.statusService === undefined) || ($scope.statusService === null)) {
			$scope.statusService = new StatusService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.aircraftService === undefined) || ($scope.aircraftService === null)) {
			$scope.aircraftService = new AircraftService($scope, $http, $state);
		}
	}
	// TODO: radio is optional, so we can manage this condition
	if (true) {
		if (($scope.radioService === undefined) || ($scope.radioService === null)) {
			$scope.radioService = new RadioService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.weatherService === undefined) || ($scope.weatherService === null)) {
			$scope.weatherService = new WeatherService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.voiceService === undefined) || ($scope.voiceService === null)) {
			$scope.voiceService = new VoiceService($scope, $http, $state);
		}
	}
	if (true) {
		if (($scope.addonsBridge === undefined) || ($scope.addonsBridge === null)) {
			$scope.addonsBridge = new BridgeService($scope, $http, $state);
		}
	}
	$scope.fabClick = (direction, item, browserEvent) => {
		console.log(direction + " " + item + " " + browserEvent);
		// The north and south FABs only show a bar. No key event: on a page outside the
		// navigation list the keypad service answers an unknown key by going home
		if (direction == "N" || direction == "S") {
			$scope.toggleBar(direction == "N" ? "top" : "bottom");
			return;
		}
		const proxy = new KeyboardEvent("key", { key: "DOM_CLICK_" + direction });


		if (direction == "NW") {
			window.localStorage.setItem('uiSidebarLeft', $scope.Ui.get('uiSidebarLeft') == 'false' || $scope.Ui.get('uiSidebarLeft') == false);
		}

		if (direction == "NE") {
			window.localStorage.setItem('uiSidebarRight', $scope.Ui.get('uiSidebarRight') == 'false' || $scope.Ui.get('uiSidebarRight') == false);
		}


		dispatchEvent(proxy);
		if(localDisplayGetFlag("Display_Audio_Enabled") == "true" && false) {
			// Attach the buzzer volume here
			// TODO: move away and add a configuration switch
			window.gMeterBuzzerPlayer.setVolumeTo(75);
			window.gMeterBuzzerPlayer.playSinToObject(window.gMeterBuzzerPlayer, 580, 100, 0.15);
			//window.gMeterBuzzerPlayer.beepTest();
		}
	};


	/*
		$scope.leftpage = 'plates/sideleft.html';
		$scope.rightpages = 'plates/sideright.html';
		$scope.bottompage = 'plates/sidebottom.html';
		$scope.toppage = 'plates/sidetop.html';
	const openSidePanels = window.innerWidth > window.innerHeight;
	if(openSidePanels){
		$scope.Ui.turnOn("uiSidebarLeft");
		$scope.Ui.turnOn("uiSidebarRight");
	}

		*/

	// Top and bottom bars, docs/tech-debt/top-bottom-bars.md
	// They and the north and south FABs need the height: never on the 480x480 round
	// panel nor at 800x480, even if a bar was left shown in localStorage
	$scope.barsAllowed = window.innerHeight > 480;
	$scope.uiSidebarTop = localDisplayGetFlag("uiSidebarTop")  == "true";
	$scope.uiSidebarBottom = localDisplayGetFlag("uiSidebarBottom")  == "true";
	if (($scope.displayService === undefined) || ($scope.displayService === null)) {
		$scope.displayService = new DisplayService($scope);
	}

	/**
	 * toggleBar: show or hide a bar, for the FABs, the hide keys and the menu
	 * @param {*} bar - "top" or "bottom"
	 */
	$scope.toggleBar = function (bar) {
		const name = bar == "top" ? "uiSidebarTop" : "uiSidebarBottom";
		$scope[name] = !$scope[name];
		window.localStorage.setItem(name, $scope[name]);
	};

	/**
	 * togglePanel: open or close a side panel and remember it
	 * @param {*} name - "uiSidebarLeft" or "uiSidebarRight"
	 */
	$scope.togglePanel = function (name) {
		$scope.Ui.toggle(name);
		window.localStorage.setItem(name, $scope.Ui.isActive(name));
	};

	// Full screen only: the pilot who pressed it keeps the key they pressed
	function toggleFullScreen() {
		const request = document.fullscreenElement ? document.exitFullscreen() : document.body.requestFullscreen();
		if (request !== undefined && request.catch !== undefined) {
			request.catch(function (error) {
				console.log("Full screen: " + error);
			});
		}
		window.scrollTo(0, 1);
	}
	document.addEventListener("fullscreenchange", function () {
		$scope.$applyAsync();
	});

	// The soft keys, one row per slot and level: a key opens `href`, cycles through `pages`
	// or runs `action`. `value` names the reading BottomBarCtrl draws under the label.
	// A slot with no row is drawn as an empty key, so MENU stays on slot 6.
	// Page keys of the root level set by xiaprojects 2026-11-17
	$scope.softKeys = [
		{ level: "root", slot: 1, pages: [{ label: "SIXPACK", href: "#/sixpack" }, { label: "3D", href: "#/synthview" }], value: "qnh" },
		{ level: "root", slot: 2, pages: [{ label: "MAP", href: "#/map" }, { label: "AUTOPILOT", href: "#/autopilot" }], value: "eta" },
		{ level: "root", slot: 3, label: "TIMERS", href: "#/timers", value: "timer" },
		{ level: "root", slot: 4, pages: [{ label: "SWITCH", href: "#/switchboard" }, { label: "ADDONS", href: "#/addons" }], value: "cpu" },
		{ level: "root", slot: 5, pages: [{ label: "EMS", href: "#/ems" }, { label: "EGT", href: "#/emsegt" }], value: "battery" },
		{ level: "root", slot: 6, label: "MENU", action: "menu" },
		{ level: "menu", slot: 1, label: "LEFT PNL", action: "leftPanel" },
		{ level: "menu", slot: 2, label: "RIGHT PNL", action: "rightPanel" },
		{ level: "menu", slot: 3, label: "TOP BAR", action: "topBar" },
		{ level: "menu", slot: 4, label: "FULL SCR", action: "fullScreen" },
		{ level: "menu", slot: 5, label: "ALERTS", href: "#/alerts" },
		{ level: "menu", slot: 6, label: "BACK", action: "back" },
	];
	// What an action does, and when its lamp is lit if it has one
	const softKeyActions = {
		menu: { run: function () { $scope.softKeyLevel = "menu"; } },
		back: { run: function () { $scope.softKeyLevel = "root"; } },
		leftPanel: {
			run: function () { $scope.togglePanel("uiSidebarLeft"); },
			lit: function () { return $scope.Ui.isActive("uiSidebarLeft"); }
		},
		rightPanel: {
			run: function () { $scope.togglePanel("uiSidebarRight"); },
			lit: function () { return $scope.Ui.isActive("uiSidebarRight"); }
		},
		topBar: {
			run: function () { $scope.toggleBar("top"); },
			lit: function () { return $scope.uiSidebarTop; }
		},
		fullScreen: {
			run: toggleFullScreen,
			lit: function () { return !!document.fullscreenElement; }
		},
	};
	$scope.softKeyLevel = "root";
	// A single page key is a cycle of one page
	$scope.softKeys.forEach(function (key) {
		if (key.href !== undefined) {
			key.pages = [{ label: key.label, href: key.href }];
		}
		if (key.pages !== undefined) {
			// The page of the cycle the key opens from another page: the last one it showed
			const stored = parseInt(localDisplayGetFlag("softKeyPage_" + key.level + "_" + key.slot), 10);
			key.choice = stored >= 0 && stored < key.pages.length ? stored : 0;
		}
	});
	// The keys of each level in slot order, for the bottom bar to draw; an empty slot
	// gets a blank key so the others keep their place
	const SOFTKEY_SLOTS = 6;
	$scope.softKeyRows = {};
	$scope.softKeys.forEach(function (key) {
		($scope.softKeyRows[key.level] = $scope.softKeyRows[key.level] || []).push(key);
	});
	angular.forEach($scope.softKeyRows, function (row, level) {
		for (var slot = 1; slot <= SOFTKEY_SLOTS; slot++) {
			if (!row.some(function (key) { return key.slot == slot; })) {
				row.push({ level: level, slot: slot, empty: true });
			}
		}
		row.sort(function (a, b) { return a.slot - b.slot; });
	});
	var softKeyMenuTimer = null;

	// The index in key.pages of the page shown now, -1 when none of them is.
	// A side panel adds ?uiSidebarLeft=true to the hash
	function softKeyShownPage(key) {
		const hash = window.location.hash.split("?")[0];
		return key.pages.findIndex(function (page) { return page.href == hash; });
	}

	$scope.softKeyHasLamp = function (key) {
		return key.pages !== undefined || (key.action !== undefined && softKeyActions[key.action].lit !== undefined);
	};

	// A page key is lit while one of its pages is shown, an action while what it toggles is on
	$scope.softKeyLit = function (key) {
		if (key.pages !== undefined) {
			return softKeyShownPage(key) >= 0;
		}
		if (key.action === undefined) {
			return false;
		}
		const lit = softKeyActions[key.action].lit;
		return lit !== undefined && lit() == true;
	};

	// The title of a key: for a cycle the page shown now, else the one it will open
	$scope.softKeyLabel = function (key) {
		if (key.pages === undefined) {
			return key.label || "";
		}
		const shown = softKeyShownPage(key);
		return key.pages[shown >= 0 ? shown : key.choice].label;
	};

	function runSoftKey(key) {
		if (key.empty === true) {
			return;
		}
		if (key.pages !== undefined) {
			// The first press opens the page the key last showed, the next ones step the cycle
			const shown = softKeyShownPage(key);
			key.choice = shown >= 0 ? (shown + 1) % key.pages.length : key.choice;
			window.localStorage.setItem("softKeyPage_" + key.level + "_" + key.slot, key.choice);
			document.location = key.pages[key.choice].href;
			// A page key in the menu returns to the root level
			$scope.softKeyLevel = "root";
		}
		else {
			softKeyActions[key.action].run();
		}
		// The menu returns to the root level by itself, counted from the last press
		$timeout.cancel(softKeyMenuTimer);
		if ($scope.softKeyLevel == "menu") {
			softKeyMenuTimer = $timeout(function () {
				$scope.softKeyLevel = "root";
			}, SOFTKEY_MENU_SECONDS * 1000);
		}
	}

	/**
	 * softkey event: the one entry point of every soft key press, touch or keypad
	 * dispatchEvent(new CustomEvent("softkey", { detail: { slot: 3 } }))
	 * It runs the key in that slot at the current level, also with the bar hidden
	 */
	addEventListener("softkey", function (event) {
		const slot = event.detail !== undefined && event.detail !== null ? event.detail.slot : undefined;
		// From a touch this comes inside a digest, from a keypad it will not
		$scope.$evalAsync(function () {
			const key = $scope.softKeys.find(function (row) {
				return row.level == $scope.softKeyLevel && row.slot == slot;
			});
			if (key !== undefined) {
				runSoftKey(key);
			}
		});
	});

	window.setTimeout(() => {
		if (localDisplayGetFlag("uiSidebarLeft") == "true") {
			$scope.Ui.turnOn("uiSidebarLeft");
		}
		if (localDisplayGetFlag("uiSidebarRight") == "true") {
			$scope.Ui.turnOn("uiSidebarRight");
		}
	}, 100);

	$scope.fabEastEnabled = true;
	$scope.fabWestEnabled = true;

	$scope.rightpages = [
	];

	$scope.leftpages = [
	];

	// Reading Panel configuration
	for(var index = 0; index < globalInterfaceSettings.RightPages.length; index++) {
		if(globalInterfaceSettings.RightPages[index].ctrl == null) {
			globalInterfaceSettings.RightPages[index].ctrl = eval(globalInterfaceSettings.RightPages[index].ctrlName);
		}
	}
	for(var index = 0; index < globalInterfaceSettings.LeftPages.length; index++) {
		if(globalInterfaceSettings.LeftPages[index].ctrl == null) {
			globalInterfaceSettings.LeftPages[index].ctrl = eval(globalInterfaceSettings.LeftPages[index].ctrlName);
		}
	}
	$scope.rightpages = globalInterfaceSettings.RightPages;

	$scope.leftpages = globalInterfaceSettings.LeftPages;

	$scope.EMS = [
	];

	$http.get(URL_EMS_SETTINGS_GET).then(function (response) {
            var status = angular.fromJson(response.data);
			if(status.hasOwnProperty("widgets")) {
				$scope.EMS = status.widgets;
				// Gracefully load to avoid bloat the startup
				//$scope.$apply();
				// Add some fancy effects
				for(var index = 0; index < $scope.EMS.length; index++) {
					$scope.EMS[index].speedTicks = createProgressiveTicksForRoundInstrument($scope.EMS[index].maxSpeed,
						$scope.EMS[index].minSpeed,
						$scope.EMS[index].endSpeedDegree,
						$scope.EMS[index].startSpeedDegree,
						9,
						$scope.EMS[index].ceil,
						$scope.EMS[index].scale
					);
					for(var arcIndex = 0; arcIndex < $scope.EMS[index].arcs.length; arcIndex++) {
						$scope.EMS[index].arcs[arcIndex].activeColor = $scope.EMS[index].arcs[arcIndex].color;
					}
				}
				// Temperature gauges follow the pilot's unit from aircraft.json. That
				// file is fetched in parallel with this one, so when it is the slower
				// of the two the dials are redrawn by the EMS page (plates/js/ems.js).
				emsApplyPilotUnits($scope.EMS);
			}
	});
}).service('craftService', function () {
	let trafficSourceColors = {
		1: 'cornflowerblue', // ES
		2: '#FF8C00',      // UAT
		4: 'green',          // OGN
		5: '#0077be',         // AIS
		6: 'darkkhaki'     // UAT bar color
	}

	const getTrafficSourceColor = (source) => {
		if (trafficSourceColors[source] !== undefined) {
			return trafficSourceColors[source];
		} else {
			return 'gray';
		}
	}

	// THis ensures that the colors used in traffic.js and map.js for the vessels are the same
	let aircraftColors = {

		10: 'cornflowerblue',
		11: 'cornflowerblue',
		12: 'skyblue',
		13: 'skyblue',
		14: 'skyblue',

		20: 'darkorange',
		21: 'darkorange',
		22: 'orange',
		23: 'orange',
		24: 'orange',

		40: 'green',
		41: 'green',
		42: 'greenyellow',
		43: 'greenyellow',
		44: 'greenyellow'
	}

	const getAircraftColor = (aircraft) => {
		let code = aircraft.Last_source.toString() + aircraft.TargetType.toString();
		if (aircraftColors[code] === undefined) {
			return 'white';
		} else {
			return aircraftColors[code];
		}
	};

	const getVesselColor = (vessel) => {
		// https://www.navcen.uscg.gov/?pageName=AISMessagesAStatic
		firstDigit = Math.floor(vessel.SurfaceVehicleType / 10)
		secondDigit = vessel.SurfaceVehicleType - Math.floor(vessel.SurfaceVehicleType / 10) * 10;

		const categoryFirst = {
			2: 'orange',
			4: 'orange',
			5: 'orange',
			6: 'blue',
			7: 'green',
			8: 'red',
			9: 'red'
		};
		const categorySecond = {
			0: 'silver',
			1: 'cyan',
			2: 'darkblue',
			3: 'LightSkyBlue',
			4: 'LightSkyBlue',
			5: 'darkolivegreen',
			6: 'maroon',
			7: 'purple'
		};

		if (categoryFirst[firstDigit]) {
			return categoryFirst[firstDigit];
		} else if (firstDigit === 3 && categorySecond[secondDigit]) {
			return categorySecond[secondDigit];
		} else {
			return 'gray';
		}
	};

	const isTrafficAged = (aircraft, targetVar) => {
		const value = aircraft[targetVar];
		if (aircraft.TargetType === TARGET_TYPE_AIS) {
			return value > TRAFFIC_AIS_MAX_AGE_SECONDS;
		} else {
			return value > TRAFFIC_MAX_AGE_SECONDS;
		}
	};

	const getVesselCategory = (vessel) => {
		// https://www.navcen.uscg.gov/?pageName=AISMessagesAStatic
		firstDigit = Math.floor(vessel.SurfaceVehicleType / 10)
		secondDigit = vessel.SurfaceVehicleType - Math.floor(vessel.SurfaceVehicleType / 10) * 10;

		const categoryFirst = {
			2: 'Cargo',
			4: 'Cargo',
			5: 'Cargo',
			6: 'Passenger',
			7: 'Cargo',
			8: 'Tanker',
			9: 'Cargo',
		};
		const categorySecond = {
			0: 'Fishing',
			1: 'Tugs',
			2: 'Tugs',
			3: 'Dredging',
			4: 'Diving',
			5: 'Military',
			6: 'Sailing',
			7: 'Pleasure',
		};

		if (categoryFirst[firstDigit]) {
			return categoryFirst[firstDigit];
		} else if (firstDigit === 3 && categorySecond[secondDigit]) {
			return categorySecond[secondDigit];
		} else {
			return '---';
		}
	};

	const getAircraftCategory = (aircraft) => {
		const category = {
			1: 'Light',
			2: 'Small',
			3: 'Large',
			4: 'VLarge',
			5: 'Heavy',
			6: 'Fight',
			7: 'Helic',
			9: 'Glide',
			10: 'Ballo',
			11: 'Parac',
			12: 'Ultrl',
			14: 'Drone',
			15: 'Space',
			16: 'VLarge',
			17: 'Vehic',
			18: 'Vehic',
			19: 'Obstc'
		};
		return category[aircraft.Emitter_category] ? category[aircraft.Emitter_category] : '---';
	};

	return {
		getCategory: (craft) => {
			if (craft.TargetType === TARGET_TYPE_AIS) {
				return getVesselCategory(craft);
			} else {
				return getAircraftCategory(craft);
			}
		},

		getTrafficSourceColor: (source) => {
			return getTrafficSourceColor(source);
		},

		isTrafficAged: (craft) => {
			return isTrafficAged(craft, 'Age');
		},

		isTrafficAged2: (craft, targetVar) => {
			return isTrafficAged(craft, targetVar);
		},

		getTransportColor: (craft) => {
			if (craft.TargetType === TARGET_TYPE_AIS) {
				return getVesselColor(craft);
			} else {
				return getAircraftColor(craft);
			}
		}

	};

});



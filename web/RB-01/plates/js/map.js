/**
 * This file is part of RB.
 *
 * Copyright (C) 2023 XIAPROJECTS SRL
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
 * 07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box
 * 08 -> Voice Recognition Box with LLM and Natural speaking and Voice Recorder
 *
 * Community edition will be free for all builders and personal use as defined by the licensing model
 * Dual licensing for commercial agreement is available
 * Please join Discord community
 *
*/
angular.module('appControllers').controller('MapCtrl', MapCtrl);           // get the main module contollers set
MapCtrl.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval', 'craftService'];  // Inject my dependencies


var URL_GET_TILESETS = URL_HOST_PROTOCOL + URL_HOST_BASE + "/tiles/tilesets";
var URL_GET_TILE = URL_HOST_PROTOCOL + URL_HOST_BASE + "/tiles";
var URL_GET_STYLE = URL_HOST_PROTOCOL + URL_HOST_BASE + "/mapdata/styles"
// The knob's zoom range: a whole country down to the deepest level the tile sets carry
var MAP_KNOB_MIN_ZOOM = 2;
var MAP_KNOB_MAX_ZOOM = 18;

function MapCtrl($rootScope, $scope, $state, $http, $interval, craftService) {
	$scope.$parent.helppage = 'plates/radar-help.html';

	$scope.aircraftSymbols = new ol.source.Vector();
	$scope.aircraftTrails = new ol.source.Vector();

	let osm = new ol.layer.Tile({
		title: '<i class="fa fa-cloud"></i> OSM',
		type: 'base',
		source: new ol.source.OSM()
	});

	let openaip = new ol.layer.Tile({
		title: '<i class="fa fa-cloud"></i> OpenAIP',
		type: 'overlay',
		visible: false,
		source: new ol.source.XYZ({
			url: 'https://api.tiles.openaip.net/api/data/openaip/{z}/{x}/{y}.png?apiKey=f64474b4ab9d2f6bacb2f30d4680e8ae'
		})
	});

	// Terrain overlay: the synthetic view's terrain window, coloured against our
	// GPS altitude by the same rule (globalTerrainColor): green clear, yellow
	// within the caution band, red above us, blue water. Outside the window, or
	// before the first fix, nothing is drawn: no data is not clear terrain.
	const TERRAIN_REDRAW_METERS = 15;
	const TERRAIN_OPACITY = 0.4;
	$scope.terrainGrid = null;	// the window, globalTerrainGrid.data (js/global.js)
	$scope.terrainAltitude = null;	// metres MSL the overlay is coloured for
	let terrainCanvas = document.createElement('canvas');

	function drawTerrain(extent, resolution, pixelRatio, size) {
		const width = Math.round(size[0]);
		const height = Math.round(size[1]);
		terrainCanvas.width = width;	// also clears it
		terrainCanvas.height = height;
		const grid = $scope.terrainGrid;
		const altitude = $scope.terrainAltitude;
		if (!grid || altitude === null || !width || !height)
			return terrainCanvas;

		// Web Mercator is separable: a pixel column is one longitude and a pixel
		// row one latitude, so find the grid column and row once for each.
		const start = grid.planimetry.start;
		const columns = new Int32Array(width);
		for (let x = 0; x < width; x++) {
			const lon = ol.proj.toLonLat([extent[0] + (x + 0.5) * (extent[2] - extent[0]) / width, 0])[0];
			columns[x] = Math.floor((lon - start.lon) / grid.moltipliers.lon);
		}
		const context = terrainCanvas.getContext('2d');
		const image = context.createImageData(width, height);
		const pixels = image.data;
		for (let y = 0; y < height; y++) {
			const lat = ol.proj.toLonLat([0, extent[3] - (y + 0.5) * (extent[3] - extent[1]) / height])[1];
			const i = Math.floor((lat - start.lat) / grid.moltipliers.lat);
			if (i < 0 || i >= grid.terrainData.length)
				continue;
			const row = grid.terrainData[i];
			for (let x = 0, p = y * width * 4; x < width; x++, p += 4) {
				const j = columns[x];
				if (j < 0 || j >= row.length)
					continue;
				const color = globalTerrainColor(row[j], altitude);
				pixels[p] = color[0] * 255;
				pixels[p + 1] = color[1] * 255;
				pixels[p + 2] = color[2] * 255;
				pixels[p + 3] = 255;
			}
		}
		context.putImageData(image, 0, 0);
		return terrainCanvas;
	}

	let terrainSource = new ol.source.ImageCanvas({
		canvasFunction: drawTerrain,
		ratio: 1,
		imageSmoothing: false
	});
	let terrainLayer = new ol.layer.Image({
		title: 'Terrain',
		type: 'overlay',
		className: 'map-terrain',
		opacity: TERRAIN_OPACITY,
		// The saved choice is restored with the other layers once the tilesets
		// are in; read it now, so an overlay left off downloads nothing.
		visible: localStorage.getItem('stratux.map.layers.Terrain.visible') !== 'false',
		source: terrainSource
	});

	// The overlay draws the terrain window the synthetic view shares
	// (globalLoadTerrainGrid, js/global.js). Asking for it on every fix is what
	// moves the window once the aircraft is half way to its edge. While the
	// overlay is off the map asks for nothing, so it downloads nothing.
	let terrainPosition = null;	// [lat, lon] of the last fix
	function followTerrain() {
		if (!(terrainLayer.getVisible() || glideLayer.getVisible()) || terrainPosition === null)
			return;
		globalLoadTerrainGrid(terrainPosition[0], terrainPosition[1])
			.then((grid) => {
				if (grid === $scope.terrainGrid)
					return;
				$scope.terrainGrid = grid;
				terrainSource.changed();
				updateGlide(null, true);
			})
			.catch((error) => console.warn('Map terrain overlay unavailable:', error));
	}
	terrainLayer.on('change:visible', followTerrain);

	// Glide range: the area reachable in a best-glide descent from where we are,
	// over the terrain window and with the estimated wind (glideReach,
	// js/glidereach.js; parameters from aircraft.json "bestGlide"). Drawn only
	// with a GPS fix, the terrain window and some height above the clearance.
	const GLIDE_RECOMPUTE_MS = 1000;
	$scope.glideSource = new ol.source.Vector();
	$scope.glideReach = null;	// the last glideReach result, null when none is drawn
	let glideLayer = new ol.layer.Vector({
		title: 'Glide range',
		type: 'overlay',
		className: 'map-glide',
		source: $scope.glideSource,
		visible: localStorage.getItem('stratux.map.layers.Glide range.visible') !== 'false',
		zIndex: 8,	// above the maps and the terrain, below traffic trails and symbols
		style: [
			new ol.style.Style({
				stroke: new ol.style.Stroke({ color: 'rgba(0, 0, 0, 0.8)', width: 5 })
			}),
			new ol.style.Style({
				fill: new ol.style.Fill({ color: 'rgba(255, 0, 255, 0.12)' }),
				stroke: new ol.style.Stroke({ color: '#ff00ff', width: 2.5, lineDash: [10, 6] })
			})
		]
	});
	let glideSituation = null;	// the last situation
	let glideComputedAt = 0;
	function updateGlide(msg, force) {
		if (msg)
			glideSituation = msg;
		const now = Date.now();
		if (!force && now - glideComputedAt < GLIDE_RECOMPUTE_MS)
			return;
		glideComputedAt = now;
		const s = glideSituation;
		const params = glideParameters(window.aircraftData);
		let reach = null;
		if (s && params.enabled && glideLayer.getVisible() && s.GPSFixQuality > 0) {
			const wind = (params.useWind && s.WindValid) ? { from: s.WindDirection, speed: s.WindSpeed } : null;
			reach = glideReach($scope.terrainGrid, s.GPSLatitude, s.GPSLongitude, s.GPSAltitudeMSL, params, wind);
		}
		$scope.glideReach = reach;
		$scope.glideFor = s ? [s.GPSLatitude, s.GPSLongitude, s.GPSAltitudeMSL] : null;
		$scope.glideSource.clear();
		if (reach) {
			const ring = reach.points.map((p) => ol.proj.fromLonLat([p[1], p[0]]));
			ring.push(ring[0]);
			$scope.glideSource.addFeature(new ol.Feature({ geometry: new ol.geom.Polygon([ring]) }));
		}
	}
	glideLayer.on('change:visible', () => {
		followTerrain();
		updateGlide(null, true);
	});

	// The projected path of the own aircraft (js/projection.js, docs/projected-path.md): where it
	// will be in the projection time if speed and turn stay as they are. None without a current fix.
	const PROJECTION_COLOR = '#00ffff';
	const PROJECTION_MARK_PX = 6;		// half the length of a minute mark
	const PROJECTION_MARKS_APART_PX = 12;	// closer than this: no marks
	const PROJECTION_SETTINGS_RETRY_MS = 5000;
	const projection = projectionCreate();
	$scope.projectionMinutes = null;	// null until the daemon has answered: no path
	$scope.projectionShown = null;		// the path drawn, for the tests
	$scope.projectionSource = new ol.source.Vector();
	const projectionLines = (geometry) => [
		new ol.style.Style({ geometry: geometry, stroke: new ol.style.Stroke({ color: 'rgba(0, 0, 0, 0.8)', width: 6 }) }),
		new ol.style.Style({ geometry: geometry, stroke: new ol.style.Stroke({ color: PROJECTION_COLOR, width: 3 }) })
	];
	function projectionStyle(feature, resolution) {
		const styles = projectionLines(feature.getGeometry());
		const path = feature.get('path');
		const meters = ol.proj.getPointResolution('EPSG:3857', resolution, feature.getGeometry().getFirstCoordinate());
		if (path.minuteNm * 1852 / meters < PROJECTION_MARKS_APART_PX)
			return styles;
		path.marks.forEach((mark) => {
			const p = ol.proj.fromLonLat([mark.at[1], mark.at[0]]), a = mark.track * Math.PI / 180;
			const x = Math.cos(a) * PROJECTION_MARK_PX * resolution, y = -Math.sin(a) * PROJECTION_MARK_PX * resolution;
			styles.push(...projectionLines(new ol.geom.LineString([[p[0] - x, p[1] - y], [p[0] + x, p[1] + y]])));
		});
		const last = path.marks[path.marks.length - 1];
		if (path.whole && last)
			styles.push(new ol.style.Style({
				geometry: new ol.geom.Point(ol.proj.fromLonLat([last.at[1], last.at[0]])),
				text: new ol.style.Text({
					text: last.minute + ' min',
					font: 'bold 14px sans-serif',
					// ahead of the end, clear of the line
					offsetX: 28 * Math.sin(last.track * Math.PI / 180),
					offsetY: -16 * Math.cos(last.track * Math.PI / 180),
					fill: new ol.style.Fill({ color: PROJECTION_COLOR }),
					stroke: new ol.style.Stroke({ color: 'rgba(0, 0, 0, 0.8)', width: 4 })
				})
			}));
		return styles;
	}
	const projectionLayer = new ol.layer.Vector({
		title: 'My path',
		type: 'overlay',
		className: 'map-projection',
		source: $scope.projectionSource,
		visible: localStorage.getItem('stratux.map.layers.My path.visible') !== 'false',
		zIndex: 8.5,	// above the glide range, below traffic trails and symbols
		style: projectionStyle
	});
	function drawProjection() {
		const path = projectionPath(projection, performance.now(), $scope.projectionMinutes);
		if (path === null && $scope.projectionShown === null)
			return;
		$scope.projectionShown = path;
		$scope.projectionSource.clear();
		if (path) {
			const line = new ol.geom.LineString(path.points.map((p) => ol.proj.fromLonLat([p[1], p[0]])));
			$scope.projectionSource.addFeature(new ol.Feature({ geometry: line, path: path }));
		}
	}
	// Our own symbol, its centre on the position: an aircraft turned to the track, a ring when there is none
	const ownSymbol = (file) => new ol.style.Style({ image: new ol.style.Icon({ src: 'img/actype/' + file }) });
	const ownAircraft = ownSymbol('own.svg'), ownNoDirection = ownSymbol('own-nodirection.svg');
	function drawOwnSymbol() {
		if (!$scope.gpsLayer)
			return;
		const track = projectionTrack(projection, performance.now());
		const style = track === null ? ownNoDirection : ownAircraft;
		style.getImage().setRotation(toRadians(track || 0));
		$scope.gpsLayer.getSource().getFeatures()[0].setStyle(style);
	}
	function updateProjection(msg) {
		projectionFix(projection, msg, performance.now());
		drawProjection();
		drawOwnSymbol();
	}

	// The projected paths of the traffic: straight, at the speed and track each target reports.
	// Not in the direction that computeTrackFromPositions works out: that only turns the symbol.
	$scope.trafficPaths = new ol.source.Vector();
	const trafficPathsLayer = new ol.layer.Vector({
		title: 'Traffic paths',
		type: 'overlay',
		className: 'map-traffic-paths',
		source: $scope.trafficPaths,
		visible: localStorage.getItem('stratux.map.layers.Traffic paths.visible') !== 'false',
		zIndex: 8.3	// above the glide range, below our own path
	});
	function removeTrafficPath(aircraft) {
		if (aircraft.path)
			$scope.trafficPaths.removeFeature(aircraft.path);
		aircraft.path = null;
	}
	function drawTrafficPath(aircraft) {
		const minutes = $scope.projectionMinutes;
		const end = projectionTarget(aircraft, aircraft.report, performance.now(), minutes);
		if (end === null) {
			removeTrafficPath(aircraft);
			return;
		}
		const points = [];
		for (let i = 0; i <= minutes; i++) {
			const p = projectionPlace(aircraft.Lat, aircraft.Lng, [end[0] * i / minutes, end[1] * i / minutes]);
			points.push(ol.proj.fromLonLat([p[1], p[0]]));
		}
		if (!aircraft.path) {
			aircraft.path = new ol.Feature({ geometry: new ol.geom.LineString(points) });
			$scope.trafficPaths.addFeature(aircraft.path);
		} else {
			aircraft.path.getGeometry().setCoordinates(points);
		}
		const color = craftService.getTransportColor(aircraft);
		if (aircraft.path.get('color') !== color) {
			aircraft.path.set('color', color);
			aircraft.path.setStyle(new ol.style.Style({ stroke: new ol.style.Stroke({ color: color, width: 2 }) }));
		}
	}

	// When the messages stop, nothing else would take the paths away
	const projectionTimer = $interval(() => {
		drawProjection();
		drawOwnSymbol();
		$scope.aircraft.forEach(drawTrafficPath);
	}, 500, 0, false);
	let projectionRetry = null;
	function readProjectionMinutes() {
		$http.get(URL_SETTINGS_GET).then((response) => {
			$scope.projectionMinutes = projectionMinutes(angular.fromJson(response.data));
			drawProjection();
			$scope.aircraft.forEach(drawTrafficPath);
		}, () => {
			projectionRetry = setTimeout(readProjectionMinutes, PROJECTION_SETTINGS_RETRY_MS);
		});
	}
	readProjectionMinutes();
	$scope.$on('$destroy', () => {
		$interval.cancel(projectionTimer);
		clearTimeout(projectionRetry);
	});

	function updateTerrainAltitude(msg) {
			terrainPosition = [msg.GPSLatitude, msg.GPSLongitude];
			followTerrain();
		updateGlide(msg, false);
		const altitude = msg.GPSAltitudeMSL * 0.3048;	// feet, as synthview.js reads it
		if ($scope.terrainAltitude !== null && Math.abs(altitude - $scope.terrainAltitude) < TERRAIN_REDRAW_METERS)
			return;
		$scope.terrainAltitude = altitude;
		terrainSource.changed();
	}


	// Dynamic MBTiles layers
	$http.get(URL_GET_TILESETS).then(function (response) {
		var tilesets = angular.fromJson(response.data);
		for (let file in tilesets) {
			let meta = tilesets[file];
			let name = (meta.name ? meta.name : file);
			let baselayer = meta.type && meta.type == 'baselayer';
			let format = meta.format ? meta.format : 'png';
			let minzoom = meta.minzoom ? parseInt(meta.minzoom) : 1;
			let maxzoom = meta.maxzoom ? parseInt(meta.maxzoom) : 18;
			let styleurl = meta.stratux_style_url

			let ext = [-180, -85, 180, 85];
			if (meta.bounds) {
				ext = meta.bounds.split(',').map(Number)
			}
			ext = ol.proj.transformExtent(ext, 'EPSG:4326', 'EPSG:3857')

			let layer = undefined;
			if (format.toLowerCase() == 'pbf') {
				const vt = new ol.layer.VectorTile({
					title: name,
					type: baselayer ? 'base' : 'overlay',
					extent: ext,
					source: new ol.source.VectorTile({
						url: URL_GET_TILE + '/' + file + '/{z}/{x}/{-y}.' + format,
						format: new ol.format.MVT(),
						maxZoom: maxzoom,
						minZoom: minzoom,
					})
				});
				if (styleurl) {
					fetch(styleurl).then(function (response) {
						response.json().then(function (style) {
							olms.stylefunction(vt, style, meta.id);
						});
					});
				}
				layer = vt;
			} else {
				layer = new ol.layer.Tile({
					title: name,
					type: baselayer ? 'base' : 'overlay',
					extent: ext,
					source: new ol.source.XYZ({
						url: URL_GET_TILE + '/' + file + '/{z}/{x}/{-y}.' + format,
						maxZoom: maxzoom,
						minZoom: minzoom,
					})
				});
			}
			if (baselayer)
				$scope.map.getLayers().insertAt(0, layer);
			else
				$scope.map.addLayer(layer);
		}
		$scope.map.addLayer(aircraftSymbolsLayer);
		$scope.map.addLayer(aircraftTrailsLayer);

		// Restore layer visibility
		$scope.map.getLayers().forEach((layer) => {
			const title = layer.get('title');
			if (!title) return;
			const key = 'stratux.map.layers.' + title + '.visible';
			const oldState = localStorage.getItem(key);
			if (oldState) {
				layer.setVisible((oldState === 'true'));
			}
		});

		// listener to remember enabled layers
		$scope.map.getLayers().forEach((layer) => {
			layer.on('change:visible', (ev) => {
				const title = ev.target.get('title');
				if (!title) return;
				const visible = ev.target.get('visible');
				const key = 'stratux.map.layers.' + title + '.visible';
				localStorage.setItem(key, visible);
			});
		});
	});

	let aircraftSymbolsLayer = new ol.layer.Vector({
		title: 'Aircraft symbols',
		source: $scope.aircraftSymbols,
		zIndex: 10
	});
	let aircraftTrailsLayer = new ol.layer.Vector({
		title: 'Aircraft trails 5NM',
		source: $scope.aircraftTrails,
		// where a target has been: grey dots, not to be read as its path, a line in its colour
		style: [['rgba(255, 255, 255, 0.7)', 5], ['#505050', 3]].map(([color, width]) => new ol.style.Style({
			stroke: new ol.style.Stroke({ color: color, width: width, lineDash: [0, 8], lineCap: 'round' })
		})),
		zIndex: 9
	});

	$scope.map = new ol.Map({
		target: 'map_display',
		layers: [
			osm,
			terrainLayer,	// above the base maps, below the aeronautical overlays
			openaip,
			glideLayer,
			trafficPathsLayer,
			projectionLayer
		],
		view: new ol.View({
			center: ol.proj.fromLonLat([10.0, 52.0]),
			zoom: 4,
			enableRotation: false
		})
	});
	$scope.map.addControl(new ol.control.LayerSwitcher());

	$scope.aircraft = [];


	/** 
		Returns path to SVG icon and bool indicating if it's a rotatable icon (not ballon/skydiver)
	 */
	// [symbol, whether it turns with the direction]. Those with a nose need a direction to show:
	// without one they are drawn as a diamond.
	function createPlaneSvg(aircraft) {
		const symbol = emitterSvg(aircraft);
		return symbol[1] && aircraft.direction === null ? ['img/actype/nodirection.svg', false] : symbol;
	}

	function emitterSvg(aircraft) {
		if (aircraft.TargetType === TARGET_TYPE_AIS)
			return ['img/actype/vessel.svg', true];

		switch (aircraft.Emitter_category) {
			case 1:
			case 6:
				return ['img/actype/light.svg', true];
			case 2:
			case 3:
			case 4:
			case 5:
				return ['img/actype/heavy.svg', true];
			case 7:
				return ['img/actype/helicopter.svg', true];
			case 9:
				return ['img/actype/glider.svg', true];
			case 10:
				return ['img/actype/lighter-than-air.svg', false];
			case 11:
			case 12:
				return ['img/actype/skydiver.svg', false];
			default:
				return ['img/actype/undef.svg', true];
		}

		return ['img/actype/undef.svg', true];
	}

	// Converts from degrees to radians.
	function toRadians(degrees) {
		return degrees * Math.PI / 180;
	};

	// Converts from radians to degrees.
	function toDegrees(radians) {
		return radians * 180 / Math.PI;
	}

	function bearing(startLng, startLat, destLng, destLat) {
		startLat = toRadians(startLat);
		startLng = toRadians(startLng);
		destLat = toRadians(destLat);
		destLng = toRadians(destLng);

		y = Math.sin(destLng - startLng) * Math.cos(destLat);
		x = Math.cos(startLat) * Math.sin(destLat) - Math.sin(startLat) * Math.cos(destLat) * Math.cos(destLng - startLng);
		brng = Math.atan2(y, x);
		brng = toDegrees(brng);
		return (brng + 360) % 360;
	}

	function distance(lon1, lat1, lon2, lat2) {
		var R = 6371; // Radius of the earth in km
		var dLat = toRadians(lat2 - lat1);  // deg2rad below
		var dLon = toRadians(lon2 - lon1);
		var a =
			Math.sin(dLat / 2) * Math.sin(dLat / 2) +
			Math.cos(toRadians(lat1)) * Math.cos(toRadians(lat2)) *
			Math.sin(dLon / 2) * Math.sin(dLon / 2)
			;
		var c = 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a));
		var d = R * c; // Distance in km
		return d;
	}

	function computeTrackFromPositions(aircraft) {
		let dist = 0;
		let prev = [aircraft.Lng, aircraft.Lat]

		// Scan backwards until we have at least 500m of position data
		for (var i = aircraft.posHistory.length - 1; i >= 0; i--) {
			dist += distance(prev[0], prev[1], aircraft.posHistory[i][0], aircraft.posHistory[i][1]);
			prev = aircraft.posHistory[i];
			if (dist >= 0.5)
				break;

		}
		if (dist != 0 && i >= 0) {
			return bearing(aircraft.posHistory[i][0], aircraft.posHistory[i][1], aircraft.Lng, aircraft.Lat);
		}
		return null;
	}

	function clipPosHistory(aircraft, maxLenKm) {
		let dist = 0;
		for (var i = aircraft.posHistory.length - 2; i >= 0; i--) {
			let prev = aircraft.posHistory[i + 1];
			let curr = aircraft.posHistory[i];
			dist += distance(prev[0], prev[1], curr[0], curr[1]);
			if (dist > maxLenKm)
				break;
		}
		if (i > 0)
			aircraft.posHistory = aircraft.posHistory.slice(i);
	}

	function updateOpacity(aircraft) {
		// For AIS sources we set full opacity for 30 minutes
		let opacity
		if (craftService.isTrafficAged(aircraft)) {
			opacity = 0.0
		} else if (aircraft.TargetType === TARGET_TYPE_AIS) {
			opacity = 1.0;
		} else { // For other sources it's based on seconds
			// TRAFFIC_MAX_AGE_SECONDS is also when isTrafficAged removes the target. A canvas ignores
			// an opacity outside 0..1 and draws at full strength, so old traffic looked fresh (#270).
			opacity = Math.min(1.0, Math.max(0.0, 1.0 - (aircraft.Age / TRAFFIC_MAX_AGE_SECONDS)));
		}
		aircraft.marker.getStyle().getImage().setOpacity(opacity);
	}

	function updateVehicleText(aircraft) {
		let text = [];
		if (aircraft.Tail.length > 0)
			text.push(aircraft.Tail);
		if (aircraft.TargetType !== TARGET_TYPE_AIS) {
			text.push(aircraft.Alt + 'ft');
		}
		if (aircraft.Speed_valid && aircraft.Speed > 0.1)
			text.push(aircraft.Speed + 'kt')
		aircraft.marker.getStyle().getText().setText(text.join('\n'));
	}

	function updateAircraftTrail(aircraft) {
		if (!aircraft.posHistory || aircraft.posHistory.length < 2)
			return;

		let coords = [];
		for (let c of aircraft.posHistory)
			coords.push(ol.proj.fromLonLat(c));
		coords.push(ol.proj.fromLonLat([aircraft.Lng, aircraft.Lat]));

		let trailFeature = aircraft.trail;
		if (!aircraft.trail) {
			trailFeature = new ol.Feature({
				geometry: new ol.geom.LineString(coords)
			});
			aircraft.trail = trailFeature;
			$scope.aircraftTrails.addFeature(trailFeature);
		} else {
			trailFeature.getGeometry().setCoordinates(coords);
		}
	}

	function isSameAircraft(addr1, addrType1, addr2, addrType2) {
		if (addr1 != addr2)
			return false;
		// Both aircraft have the same address and it is either an ICAO address for both,
		// or a non-icao address for both.
		// 1 = non-icao, everything else = icao
		if ((addrType1 == 1 && addrType2 == 1) || (addrType1 != 1 && addrType2 != 1))
			return true;

		return false;
	}

	$scope.onMessage = function (event) {
		let aircraft = event.detail;
		if (!aircraft.Position_valid || craftService.isTrafficAged(aircraft)) {
			// The symbol stays and fades, but where the target goes is no longer known
			$scope.aircraft.filter((a) => isSameAircraft(a.Icao_addr, a.Addr_type, aircraft.Icao_addr, aircraft.Addr_type)).forEach((a) => {
				a.report = null;
				removeTrafficPath(a);
			});
			return;
		}
		aircraft.receivedTs = Date.now();
		let prevColor = undefined;
		let oldIcon = undefined;

		// It is only a 'real' update, if the traffic's Age actually changes.
		// If it doesn't, don't restart animation (only interpolated position).
		let updateIndex = -1;
		for (let i in $scope.aircraft) {
			if (isSameAircraft($scope.aircraft[i].Icao_addr, $scope.aircraft[i].Addr_type, aircraft.Icao_addr, aircraft.Addr_type)) {
				let oldAircraft = $scope.aircraft[i];
				prevColor = craftService.getTransportColor(oldAircraft);
				aircraft.marker = oldAircraft.marker;
				aircraft.trail = oldAircraft.trail;
				aircraft.path = oldAircraft.path;
				aircraft.report = projectionReport(aircraft, performance.now(), oldAircraft.report);
				aircraft.posHistory = oldAircraft.posHistory;

				let prevRecordedPos = aircraft.posHistory[aircraft.posHistory.length - 1];
				// remember one coord each 100m
				if (distance(prevRecordedPos[0], prevRecordedPos[1], aircraft.Lng, aircraft.Lat) > 0.1) {
					aircraft.posHistory.push([aircraft.Lng, aircraft.Lat]);
				}

				// At most 9.25km per aircraft
				aircraft.posHistroy = clipPosHistory(aircraft, 9.25);

				oldIcon = oldAircraft.icon;
				$scope.aircraft[i] = aircraft;
				updateIndex = i;
			}
		}
		if (updateIndex < 0) {
			aircraft.report = projectionReport(aircraft, performance.now(), null);
			$scope.aircraft.push(aircraft);
			aircraft.posHistory = [[aircraft.Lng, aircraft.Lat]];
		}

		// Not sent: from the last positions, null when it has not moved far enough. Track stays as received.
		aircraft.direction = trafficTrackKnown(aircraft) ? aircraft.Track : computeTrackFromPositions(aircraft);

		let acPosition = [aircraft.Lng, aircraft.Lat];

		if (!aircraft.marker) {
			let offsetY = 40;
			if (aircraft.TargetType === TARGET_TYPE_AIS) {
				offsetY = 20;
			}

			let planeStyle = new ol.style.Style({
				text: new ol.style.Text({
					text: '',
					offsetY: offsetY,
					font: 'bold 1em sans-serif',
					stroke: new ol.style.Stroke({ color: 'white', width: 2 }),
				})
			});
			let planeFeature = new ol.Feature({
				geometry: new ol.geom.Point(ol.proj.fromLonLat(acPosition))
			});
			planeFeature.setStyle(planeStyle);

			aircraft.marker = planeFeature;
			$scope.aircraftSymbols.addFeature(planeFeature);
		} else {
			aircraft.marker.getGeometry().setCoordinates(ol.proj.fromLonLat(acPosition));
			updateAircraftTrail(aircraft);
		}

		drawTrafficPath(aircraft);
		updateVehicleText(aircraft);
		const [icon, rotatable] = createPlaneSvg(aircraft);
		aircraft.icon = icon;
		if (!prevColor || prevColor != craftService.getTransportColor(aircraft) || oldIcon != icon) {
			let imageStyle = new ol.style.Icon({
				opacity: 1.0,
				src: icon,
				anchor: [0.5, 0.5],
				anchorXUnits: 'fraction',
				anchorYUnits: 'fraction',
				color: craftService.getTransportColor(aircraft)
			});
			aircraft.marker.getStyle().setImage(imageStyle); // to update the color if latest source changed
		}
		updateOpacity(aircraft);
		aircraft.marker.getStyle().getImage().setRotation(rotatable ? toRadians(aircraft.direction) : 0);
	}

	$scope.updateAges = function () {
		let now = Date.now();
		for (let ac of $scope.aircraft) {
			// Remember the "Age" value when we received the traffic
			if (!ac.ageReceived)
				ac.ageReceived = ac.Age;
			ac.Age = ac.ageReceived + (now - ac.receivedTs) / 1000.0;
			updateOpacity(ac);
		}
	}

	$scope.removeStaleTraffic = function () {
		let now = Date.now();
		for (let i = 0; i < $scope.aircraft.length; i++) {
			let aircraft = $scope.aircraft[i];
			if (craftService.isTrafficAged(aircraft)) {
				if (aircraft.marker)
					$scope.aircraftSymbols.removeFeature(aircraft.marker);
				if (aircraft.trail)
					$scope.aircraftTrails.removeFeature(aircraft.trail);
				removeTrafficPath(aircraft);
				$scope.aircraft.splice(i, 1);
				i--;
			}
		}
	}

	$scope.update = function () {
		if (($scope === undefined) || ($scope === null) || $state.current.controller != 'MapCtrl') {
			$interval.cancel($scope.updateTimer);
			return;
		}
		$scope.updateAges();
		$scope.removeStaleTraffic();
	}

	function updateMyLocation(msg) {
		const lat = msg.GPSLatitude;
		const lon = msg.GPSLongitude;
		/* Since we have a restore of latest known position, we don't want to hide it if the GPS is not fixed
		const fix = msg.GPSFixQuality
		if (fix <= 0)
			return;
		*/
		const layer = getOrCreateGpsLayer(lat, lon);
		const source = layer.getSource();

		const geom = new ol.geom.Point(ol.proj.fromLonLat([lon, lat]));
		source.getFeatures()[0].setGeometry(geom);
	}


	function getOrCreateGpsLayer(lat, lon) {
		if ($scope.gpsLayer)
			return $scope.gpsLayer;

		pos = ol.proj.fromLonLat([lon, lat])
		$scope.map.setView(new ol.View({
			center: pos,
			zoom: 10,
			enableRotation: false
		}));


		$scope.gpsLayer = new ol.layer.Vector({
			zIndex: 8.7,	// above our glide range and path, below the traffic
			source: new ol.source.Vector({
				features: [
					new ol.Feature({
						geometry: new ol.geom.Point(pos),
						name: 'Your GPS position'
					})
				]
			}),
			style: ownNoDirection	// until drawOwnSymbol() knows better
		});
		$scope.map.addLayer($scope.gpsLayer);
		return $scope.gpsLayer;
	}

	$state.get('map').onEnter = function () {
		// everything gets handled correctly by the controller
	};

	$state.get('map').onExit = function () {

		// stop stale traffic cleanup
		$interval.cancel($scope.updateTimer);
	}
	// Try to wait for situation update, this will allow to calculate also the first point
	function situationUpdated(event) {
		if (($scope === undefined) || ($scope === null) || $state.current.controller != 'MapCtrl') {
			removeEventListener("SituationUpdated", situationUpdated);
			return; // we are getting called once after clicking away from the status page
		}
		updateMyLocation(event.detail);
		updateTerrainAltitude(event.detail);
		updateProjection(event.detail);
		const noFix = !(event.detail.GPSFixQuality > 0);
		if (noFix !== $scope.gpsNoFix) {
			$scope.gpsNoFix = noFix;
			$scope.$applyAsync();
		}
	}
	$scope.gpsNoFix = !(window.situation?.GPSFixQuality > 0);

	addEventListener("SituationUpdated", situationUpdated);
	addEventListener("TrafficUpdated", $scope.onMessage);

	// The knob zooms: PREV out, NEXT in, one level a click about the middle of the map, as
	// the pinch does. Whole levels, from wherever a pinch left it. No focus to move on this
	// page: docs/tech-debt/keypad-page-navigation.md, 3.1 rule 3
	$scope.knobZoom = function (direction) {
		const view = $scope.map.getView();
		const zoom = view.getZoom();
		if (zoom === undefined) {
			return;
		}
		const low = Math.max(MAP_KNOB_MIN_ZOOM, view.getMinZoom());
		const high = Math.min(MAP_KNOB_MAX_ZOOM, view.getMaxZoom());
		const next = Math.min(high, Math.max(low, Math.round(zoom) + direction));
		if (next != zoom) {
			view.cancelAnimations();
			view.setZoom(next);
		}
	};

	function keypadEventListener(event) {
		if (($scope === undefined) || ($scope === null) || $state.current.controller != 'MapCtrl') {
			return; // not the routed plate: $destroy removes this listener
		}
		switch (event.key) {
			case KEYPAD_MAPPING_PREV:
				$scope.knobZoom(-1);
				break;
			case KEYPAD_MAPPING_NEXT:
				$scope.knobZoom(1);
				break;
		}
	}
	addEventListener("keypad", keypadEventListener);
	$scope.$on('$destroy', function () {
		removeEventListener("keypad", keypadEventListener);
		// The next map gets the same message object: a map left behind would put its own marker and path on it
		removeEventListener("TrafficUpdated", $scope.onMessage);
	});

	$scope.updateTimer = $interval($scope.update, 1000);
}

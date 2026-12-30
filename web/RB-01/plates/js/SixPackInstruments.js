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
angular.module('appControllers').controller('SixPackInstrumentSixpack', SixPackInstrumentSixpack);
SixPackInstrumentSixpack.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentGmetergauge', SixPackInstrumentGmetergauge);
SixPackInstrumentGmetergauge.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentSpeed', SixPackInstrumentSpeed);
SixPackInstrumentSpeed.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentAttitude', SixPackInstrumentAttitude);
SixPackInstrumentAttitude.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentAltimeter', SixPackInstrumentAltimeter);
SixPackInstrumentAltimeter.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentTurnslip', SixPackInstrumentTurnslip);
SixPackInstrumentTurnslip.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentHeading', SixPackInstrumentHeading);
SixPackInstrumentHeading.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];
angular.module('appControllers').controller('SixPackInstrumentVariometer', SixPackInstrumentVariometer);
SixPackInstrumentVariometer.$inject = ['$rootScope', '$scope', '$state', '$http', '$interval'];

function createProgressiveTicksForRoundInstrument(maxValue = 100, minValue = 0, endDegree = 330, startDegree = 0,  numberOfTicks = 0, decimalNumber = 0, scaleMoltiplier = 1) {
  var speedTicks = [];
  const arcsArc = (endDegree - startDegree);
  if(numberOfTicks<1) {
    numberOfTicks = arcsArc / 30;
  }
  const tickSpedSlots = parseInt(arcsArc / numberOfTicks); // max is 15°
  var tickSpedSlot = startDegree;
  const tickSpeedIncrement = (maxValue - minValue) / numberOfTicks;
  for (var tickSpeed = minValue; tickSpeed <= maxValue; tickSpeed += tickSpeedIncrement) {
    const degree = tickSpedSlot - 90;
    const radians = degree * Math.PI / 180;
    const left = (45 + 40 * Math.cos(radians)) + "%";
    const top = (46 + 40 * Math.sin(radians)) + "%";
    speedTicks.push({ "degree": (tickSpedSlot), "speed": Number.parseFloat(tickSpeed * scaleMoltiplier).toFixed(decimalNumber), "top": top, "left": left });
    tickSpedSlot += tickSpedSlots;
  }
  return speedTicks;
}



// create our controller function with all necessary logic
function SixPackInstrumentGmetergauge($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "gmetergauge");



  $scope.Speed = {
    "startSpeedDegree": -180,
    "endSpeedDegree": 90,
    "label": "G-Meter",
    "unit": "G",
    "speed": 0,
    "minSpeed": -3,
    "backgroundColor":"#000000",
    "maxSpeed": 6,
    "speedDegree": "45deg",
    "arcs": [
      { "color": "#ffffff", "sizeDegree": "45deg", "startDegree": "225deg" },
      { "color": "#00ff00", "sizeDegree": "90deg", "startDegree": "270deg" },
      { "color": "#ffff00", "sizeDegree": "45deg", "startDegree": "180deg" },
      { "color": "#ffff00", "sizeDegree": "90deg", "startDegree": "0deg" },
      { "color": "#ff0000", "sizeDegree": "15deg", "startDegree": "165deg" },
      { "color": "#ff0000", "sizeDegree": "15deg", "startDegree": "90deg" }
    ],
    "speedTicks": []
  };



  $scope.Speed.speedTicks = createProgressiveTicksForRoundInstrument($scope.Speed.maxSpeed, $scope.Speed.minSpeed, $scope.Speed.endSpeedDegree, $scope.Speed.startSpeedDegree,  0, 1);


  $scope.updateSituation = (situation) => {
    const newValue = Number.parseFloat(situation.AHRSGLoad).toFixed(1);
    // No minimum: there was no load factor yet, or after a reset, and the maximum is none either
    const none = !globalAHRSValueIsValid(situation.AHRSGLoadMin);
    const newLabel = (none ? "--" : Number.parseFloat(situation.AHRSGLoadMax).toFixed(1))+String.fromCodePoint(9650);
    const newUnit = (none ? "--" : Number.parseFloat(situation.AHRSGLoadMin).toFixed(1))+String.fromCodePoint(9660);
    // Max/Min also change alone, after a reset at steady G
    if($scope.Speed.speed == newValue && $scope.Speed.label == newLabel && $scope.Speed.unit == newUnit){
      return;
    }

    $scope.Speed.speed = newValue;
    $scope.Speed.label = newLabel;
    $scope.Speed.unit = newUnit;

    const arcsArc = ($scope.Speed.endSpeedDegree - $scope.Speed.startSpeedDegree);
    const speedIncrement = ($scope.Speed.maxSpeed - $scope.Speed.minSpeed);
    const ratio = speedIncrement / arcsArc;

    $scope.Speed.speedDegree = ((situation.AHRSGLoad-$scope.Speed.minSpeed) / ratio + $scope.Speed.startSpeedDegree + 90) + "deg";

    if(localDisplayGetFlag("Display_Audio_GLoad_Enabled") == "true") {
      // Audio Play on Service
    }
    else {
      window.gMeterBuzzerPlayer.beepWithGLoadFactor(situation.AHRSGLoad);
    }

  };

  // Reset Max-Min: the daemon starts them again from the G now
  $scope.gmeterReset = () => {
    $http.post(URL_GMETER_RESET).then(function (response) {
      // do nothing
    }, function (response) {
      // do nothing
    });
  };

  $scope.fabClick = (direction, item, browserEvent) => {
    if (direction == "C") {
      $scope.gmeterReset();
    }
  };

  // The knob: TAP resets Max-Min, as the centre touch zone does. PREV and NEXT have nothing to
  // change here (docs/tech-debt/keypad-page-navigation.md 3.4, a direct page)
  $scope.knob = (key) => {
    if (key == KEYPAD_MAPPING_TAP) {
      $scope.gmeterReset();
    }
  };

  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }
}



function SixPackInstrumentSpeed($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "speed");



  $scope.Speed = {
    "startSpeedDegree": 0,
    "endSpeedDegree": 330,
    "label": "GPS SPEED",
    "sourceName": "GS",
    "unit": "KMH",
    "speed": 0,
    "raw": -1,
    "sensorType": "GPSGroundSpeed",
    "minSpeed": 0,
    "backgroundColor":"#000000",
    "maxSpeed": 330,
    "speedDegree": "45deg",
    "arcs": [
      { "color": "#ffffff", "sizeDegree": "90deg", "startDegree": "45deg", "backgroundColor": "#000000" },
      { "color": "#00ff00", "sizeDegree": "90deg", "startDegree": "135deg", "backgroundColor": "#00aa00" },
      { "color": "#ffff00", "sizeDegree": "75deg", "startDegree": "225deg", "backgroundColor": "#aaaa00" },
      { "color": "#ff0000", "sizeDegree": "15deg", "startDegree": "300deg", "backgroundColor": "#aa0000" }
    ],
    "speedTicks": []
  };

   $scope.Speed.speedTicks = createProgressiveTicksForRoundInstrument($scope.Speed.maxSpeed, $scope.Speed.minSpeed, $scope.Speed.endSpeedDegree, $scope.Speed.startSpeedDegree);

  // TODO: Unify this call under a service
  if(window.aircraftData !== undefined && window.aircraftData.GPSGroundSpeed !== undefined) {
      // update the scope variables
      $scope.Speed = window.aircraftData.GPSGroundSpeed;
      $scope.Speed.speedTicks = createProgressiveTicksForRoundInstrument($scope.Speed.maxSpeed, $scope.Speed.minSpeed, $scope.Speed.endSpeedDegree, $scope.Speed.startSpeedDegree);
      $scope.VSpeeds = vSpeedDial(window.aircraftData, $scope.Speed.speedTicks);
  } else {
  $http.get(URL_AIRCRAFT_GET).then(function (response) {
        var db = angular.fromJson(response.data);
        if (db === undefined || Object.keys(db).length == 0) {
            return;
        }
        $scope.Speed = db.GPSGroundSpeed;
        $scope.Speed.speedTicks = createProgressiveTicksForRoundInstrument($scope.Speed.maxSpeed, $scope.Speed.minSpeed, $scope.Speed.endSpeedDegree, $scope.Speed.startSpeedDegree);
        $scope.VSpeeds = vSpeedDial(db, $scope.Speed.speedTicks);
        $scope.updateSituation(window.situation); // the gauge just replaced is unlabelled until then
  });
  }

  $scope.updateSituation = (situation) => {
    // SpeedKt/SpeedSource are resolved by servicesituation.js: IAS when the
    // airspeed board reports one, GPS ground speed otherwise
    const speedIsInKt = Number.parseFloat(situation.SpeedKt ?? 0).toFixed(1);
    const sourceName = situation.SpeedSource ?? "GS";
    if($scope.Speed.raw == speedIsInKt && $scope.Speed.sourceName == sourceName) {
      return;
    } else {
      $scope.Speed.raw = speedIsInKt;
      $scope.Speed.sourceName = sourceName;
    }
    $scope.Speed.pilotValue = pilotDisplayedSpeedFromKT(speedIsInKt)
    $scope.Speed.speed = parseInt($scope.Speed.pilotValue);

    const arcsArc = ($scope.Speed.endSpeedDegree - $scope.Speed.startSpeedDegree);
    const speedIncrement = ($scope.Speed.maxSpeed - $scope.Speed.minSpeed);
    const ratio = speedIncrement / arcsArc;


    if($scope.Speed.pilotValue < $scope.Speed.minSpeed) {
      $scope.Speed.speedDegree = ($scope.Speed.startSpeedDegree + 90) + "deg";
    } else if($scope.Speed.pilotValue > $scope.Speed.maxSpeed) {
      $scope.Speed.speedDegree = ($scope.Speed.endSpeedDegree + 90) + "deg";
    } else {
      $scope.Speed.speedDegree = (($scope.Speed.pilotValue-$scope.Speed.minSpeed) / ratio + $scope.Speed.startSpeedDegree + 90) + "deg";
    }
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }  
}
function SixPackInstrumentAttitude($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "attitude");

  $scope.ticks = {
    "speed":[],
    "altimeter":[],
    "heading":[],
    "pitch":[]
  };
  // Pitch ladder rungs every 5 degrees, the tens long and numbered, none on the
  // horizon itself; placed by attitude.html at 1cqh a degree (RB-HLR-ATT-550)
  for(var rungDeg = 90; rungDeg >= -90; rungDeg -= 5){
    if(rungDeg != 0) {
      $scope.ticks.pitch.push({"deg": rungDeg, "major": rungDeg % 10 == 0, "label": String(Math.abs(rungDeg))});
    }
  }


  const SPEED_TAPE_STEP = 10;     // units a cell of the speed tape
  const SPEED_TAPE_END = 400;
  const SPEED_TAPE_NONE = "#0000004c";
  for(var tickIndex = SPEED_TAPE_END/SPEED_TAPE_STEP;tickIndex>=0;tickIndex--){
    $scope.ticks.speed.push({"label":tickIndex+"0","color":SPEED_TAPE_NONE,"value":tickIndex*SPEED_TAPE_STEP});
  }
  // The arcs of the speed gauge as the colours of the tape, and the letters of the V-speeds
  // (js/vspeeds.js) beside them, in the bar that moves
  $scope.VSpeeds = [];
  function colourSpeedTape(aircraft) {
    $scope.ticks.speed.forEach((tick) => {
      tick.color = vSpeedCell(tick.value, SPEED_TAPE_STEP, aircraft.GPSGroundSpeed.arcs, SPEED_TAPE_NONE);
    });
    $scope.VSpeeds = vSpeedTape(aircraft, VSPEED_LINE_CQMIN / SPEED_TAPE_CQMIN_PER_UNIT, VSPEED_COLUMNS)
      .filter((mark) => mark.value <= SPEED_TAPE_END)
      .map((mark) => ({ "text": mark.text, "color": mark.color, "column": mark.column,
                        "bottom": (3 + SPEED_TAPE_CQMIN_PER_UNIT * mark.value).toFixed(2) + "cqmin" }));
  }
  for(var tickIndex = -6;tickIndex<36+6;tickIndex++){
    switch(tickIndex){
      case 0:
          $scope.ticks.heading.push({"label":"N"});
        break;
      case 18:
          $scope.ticks.heading.push({"label":"S"});
        break;
      case 9:
          $scope.ticks.heading.push({"label":"E"});
        break;
      case 27:
          $scope.ticks.heading.push({"label":"W"});
        break;
      default:
          $scope.ticks.heading.push({"label":(36+tickIndex)%36});
        break;
    }
  }
  // 192 is for FL192
  // For experimental aircraft we stick to 120
  for(var tickIndex = 120;tickIndex>=0;tickIndex--){
   $scope.ticks.altimeter.push({"label":tickIndex,"labelBig":"80"});
   $scope.ticks.altimeter.push({"label":tickIndex,"labelBig":"60"});
   $scope.ticks.altimeter.push({"label":tickIndex,"labelBig":"40"});
   $scope.ticks.altimeter.push({"label":tickIndex,"labelBig":"20"});
   $scope.ticks.altimeter.push({"label":tickIndex,"labelBig":"00"});
  }

  // TODO: Unify this call under a service
  if(window.aircraftData !== undefined && window.aircraftData.GPSGroundSpeed !== undefined) {
      // update the scope variables
      $scope.Speed = window.aircraftData.GPSGroundSpeed;
      colourSpeedTape(window.aircraftData);
  } else {
    $http.get(URL_AIRCRAFT_GET).then(function (response) {
        var db = angular.fromJson(response.data);
        if (db === undefined || Object.keys(db).length == 0) {
            return;
        }
        $scope.Speed = db.GPSGroundSpeed;
        colourSpeedTape(db);
  });
  }
  $scope.Attitude = {
    "rollDegree": "0deg",
    "pitchOrigin": "50% 0%",
    "pitchTop": "50%",
    "standalone" : true,
    "overlay": false,
    "chevrons": "",
    "fail": "",
    "slipSkid": "0cqmin",
    "slipSkidValid": false
  };
  // Slip/skid. The bar travels one of its own widths at full scale, and full
  // scale is 10 degrees - the sign and the travel of the legacy Stratux AHRS
  // renderer (web/plates/js/ahrs.js), so this ball and the synthetic view read alike.
  const SLIPSKID_FULL_SCALE = 10;   // degrees
  const SLIPSKID_BAR_WIDTH = 10.8;  // cqmin, the width of the roll pointer base

  function updateSlipSkid(skid) {
    $scope.Attitude.slipSkidValid = globalAHRSValueIsValid(skid);
    if($scope.Attitude.slipSkidValid == false) {
      $scope.Attitude.slipSkid = "0cqmin";
      return;
    }
    const clamped = Math.max(-SLIPSKID_FULL_SCALE, Math.min(SLIPSKID_FULL_SCALE, skid));
    // Positive slip moves the bar left, like the ball of an inclinometer
    $scope.Attitude.slipSkid = (-clamped / SLIPSKID_FULL_SCALE * SLIPSKID_BAR_WIDTH) + "cqmin";
  }
  // Unusual attitude: the thresholds and the hysteresis live in global.js, so
  // this ball and the synthetic view raise the chevrons at the same pitch
  // TODO: unify
  $scope.Speed = {
    "speed": 0,
    "sourceName": "GS",
    "unit": ""
  };
  $scope.Altimeter = {
    "altitude": 0,
    "text": "---",
    "valid": false,
    "QNH": 1013,
    "AutoQNH": true
  };
  $scope.TurnRate = {
    "valid": false,
    "left": "0cqmin",
    "width": "0cqmin",
    "pegged": false,
    "arrowClass": "attitude-turnrate-arrow-right"
  };
  $scope.Variometer = {
    "valid": true,
    "barTop": "50%",
    "barHeight": "0%",
    "tipTop": "50%",
    "value": "",
    "source": ""   // BARO or GPS, "" without a vertical speed
  };
  // Vertical speed strip. Full scale matches the variometer gauge, and a PFD
  // blanks the digits around zero rather than twitching them with the noise.
  const VSI_FULL_SCALE = 2000;  // fpm at either end of the strip
  const VSI_DIGITS_FROM = 100;  // fpm, below which no number is shown
  const VSI_DIGITS_STEP = 50;   // fpm the number is rounded to

  function updateVariometer(situation) {
    // The barometric rate while the barometer is current, else the GPS rate, else
    // none: the strip empties and reads --- in red (RB-HLR-ALT-200). The label names
    // the source of the value drawn (RB-HLR-ALT-280)
    const shown = globalVerticalSpeed(situation);
    const vs = shown?.fpm;
    $scope.Variometer.valid = shown !== undefined;
    $scope.Variometer.source = shown?.source ?? "";
    if($scope.Variometer.valid == false) {
      $scope.Variometer.barTop = "50%";
      $scope.Variometer.barHeight = "0%";
      $scope.Variometer.tipTop = "50%";
      $scope.Variometer.value = "---";
      return;
    }
    // Half the strip is one full scale, so this is a signed percentage of it
    const half = Math.max(-VSI_FULL_SCALE, Math.min(VSI_FULL_SCALE, vs)) / VSI_FULL_SCALE * 50;
    $scope.Variometer.barTop = (half > 0 ? 50 - half : 50) + "%";
    $scope.Variometer.barHeight = Math.abs(half) + "%";
    $scope.Variometer.tipTop = (50 - half) + "%";
    $scope.Variometer.value = Math.abs(vs) < VSI_DIGITS_FROM ? ""
      : (vs > 0 ? "+" : "-") + Math.round(Math.abs(vs) / VSI_DIGITS_STEP) * VSI_DIGITS_STEP;
  }
    $scope.Heading = {
    "heading": 0
    ,
    "text": "0"
    ,
    "valid": true
    ,
    "bugValid": false
    ,
    "bugLeft": "52cqmin"
    ,
    "sourceName":"TRK"
  };

  // Failure flags. A PFD removes the sky and ground presentation and draws a
  // red X over the attitude area when the AHRS stops supplying an attitude; the
  // daemon says so by sending ahrs.Invalid for every angle. While the IMU is
  // calibrating it is not broken, only not ready, which gets the align message
  // instead - bit 3 of AHRSStatus (main/sensors.go updateAHRSStatus).
  const AHRS_STATUS_CALIBRATING = 1 << 3;

  function updateFailures(situation) {
    const attitude = globalAHRSValueIsValid(situation.AHRSPitch)
                  && globalAHRSValueIsValid(situation.AHRSRoll);
    if(attitude == true) {
      $scope.Attitude.fail = "";
    } else {
      $scope.Attitude.fail = (situation.AHRSStatus & AHRS_STATUS_CALIBRATING) ? "align" : "fail";
    }
    // The heading box is the GPS track, and fails with the fix (RB-HLR-HDG-070)
    $scope.Heading.valid = situation.GPSFixQuality > 0 && isFinite(situation.GPSTrueCourse);
  }

  // Turn rate. The compass card runs 8cqmin per 10 degrees and its labels are
  // centred in their cells, so heading H sits at 52 + 0.8H on the card and the
  // lubber line - where the card's own translation lands the current heading -
  // is 50cqmin in. The vector ends at the heading predicted in six seconds, so
  // standard rate (3 deg/s) stops it on the 18 degree tick, as on a G1000.
  const TAPE_CQMIN_PER_DEGREE = 0.8;
  const TURN_TREND_SECONDS = 6;
  const TURN_FULL_SCALE = 18;  // degrees of predicted heading change

  function updateTurnRate(situation) {
    // AHRSTurnRate is the IMU's; the GPS works it out from the ground track and
    // is what is left when there is no IMU
    var rate = globalAHRSValueIsValid(situation.AHRSTurnRate) ? situation.AHRSTurnRate
             : (globalAHRSValueIsValid(situation.GPSTurnRate) ? situation.GPSTurnRate : undefined);
    if(rate === undefined || $scope.Heading.valid == false) {
      $scope.TurnRate.valid = false;
      $scope.TurnRate.pegged = false;
      return;
    }
    const predicted = rate * TURN_TREND_SECONDS;
    const shown = Math.max(-TURN_FULL_SCALE, Math.min(TURN_FULL_SCALE, predicted));
    const width = Math.abs(shown) * TAPE_CQMIN_PER_DEGREE;
    $scope.TurnRate.valid = true;
    $scope.TurnRate.left = (shown < 0 ? -width : 0) + "cqmin";
    $scope.TurnRate.width = width + "cqmin";
    $scope.TurnRate.pegged = Math.abs(predicted) > TURN_FULL_SCALE;
    $scope.TurnRate.arrowClass = predicted < 0 ? "attitude-turnrate-arrow-left"
                                               : "attitude-turnrate-arrow-right";
  }

  // Course bug: the bearing the autopilot is steering to, placed on the card by
  // the shortest way round so it never jumps to the far side of the compass.
  // autopilotData belongs to the main scope, which every plate inherits from.
  function updateCourseBug() {
    const bearing = $scope.autopilotData?.GPRMB?.TrueBearing;
    if($scope.autopilotData?.Active != true || !isFinite(bearing)
       || $scope.Heading.valid == false) {
      $scope.Heading.bugValid = false;
      return;
    }
    const delta = ((((bearing - $scope.Heading.heading + 180) % 360) + 360) % 360) - 180;
    $scope.Heading.bugValid = true;
    $scope.Heading.bugLeft = (52 + TAPE_CQMIN_PER_DEGREE * ($scope.Heading.heading + delta)) + "cqmin";
  }
  $scope.Wind = {
    "valid": false,
    "direction": "---°",
    "speed": "--",
    "unit": "",
    "estimated": false,
    "arrowDegree": "0deg"
  };
  // The readout is damped by createWindFilter(); arrow is the unwrapped screen angle
  const windFilter = createWindFilter();
  var windArrow = 0;

  function updateWind(situation) {
    $scope.Wind.unit = window.aircraftData?.units?.speed ?? "KMH";
    const wind = windFilter(situation);
    if(wind.valid != true) {
      $scope.Wind.valid = false;
      $scope.Wind.direction = "---°";
      $scope.Wind.speed = "--";
      $scope.Wind.estimated = false;
      return;
    }
    const from = wind.from;
    $scope.Wind.valid = true;
    $scope.Wind.direction = headingReadout(from) + "°";
    $scope.Wind.speed = Math.round(pilotDisplayedSpeedFromKT(wind.speedKt));
    $scope.Wind.estimated = wind.estimated;
    // Where the wind blows TO, relative to the nose: a headwind points down the
    // screen. The wind is true and AHRSMagHeading magnetic, so the nose is the
    // true heading. Unwrapped so crossing north turns the arrow one degree
    // instead of sending the CSS transition all the way round the other way.
    const variation = situation.MagneticVariationValid === true ? situation.MagneticVariation : 0;
    // Without a magnetic heading (no calibration) the nose is the gyro heading, else the
    // GPS track, both true, as on the heading plate
    const nose = globalAHRSValueIsValid(situation.AHRSMagHeading) ? situation.AHRSMagHeading + variation
               : globalAHRSValueIsValid(situation.AHRSGyroHeading) ? situation.AHRSGyroHeading : situation.GPSTrueCourse;
    const target = from + 180 - nose;
    windArrow += ((((target - windArrow + 180) % 360) + 360) % 360) - 180;
    $scope.Wind.arrowDegree = windArrow.toFixed(1) + "deg";
  }

  // Flight path marker. It rides a frame that moves and rolls exactly as the
  // horizon does (top at the pitch, turned by the roll about the horizon's
  // centre), so a level flight path sits on the horizon line at any bank. On
  // this plate one degree of pitch is 1 % of the plate's height, which the frame
  // (container-type: size) gives as 1cqh, used both ways so the marker is
  // conformal with the horizon. Damped over about a second; it stops at
  // FPM_LIMIT_* degrees and turns grey there, as it does on a PFD when it would
  // leave the attitude area.
  const FPM_TAU = 1000;             // ms
  const FPM_LIMIT_DRIFT = 20;       // degrees either side of the centre
  const FPM_LIMIT_VERTICAL = 25;    // degrees above or below the aircraft symbol
  // noDrift: no heading or no variation, so the marker shows the flight path
  // angle only, centred across, without its wings and with a dashed ring
  // (RB-HLR-ATT-540)
  $scope.FPM = { "valid": false, "x": 0, "y": 0, "limited": false, "noDrift": false };
  const fpmDrift = createLowPass(FPM_TAU);
  const fpmGamma = createLowPass(FPM_TAU);

  function updateFlightPathMarker(situation) {
    const angles = fpmAngles(situation);
    const speedOk = fpmGroundSpeedGate(situation.GPSGroundSpeed, $scope.FPM.valid);
    if(angles.valid != true || speedOk == false || $scope.Attitude.fail != "") {
      $scope.FPM.valid = false;
      fpmDrift.reset();
      fpmGamma.reset();
      return;
    }
    const now = Date.now();
    if(angles.driftValid != true) {
      // Not damped towards the centre: no drift is known, so none is drawn
      fpmDrift.reset();
    }
    const drift = angles.driftValid == true ? fpmDrift(angles.drift, now) : 0;
    const gamma = fpmGamma(angles.gamma, now);
    const pitch = situation.AHRSPitch;
    // y is up from the horizon; the aircraft symbol is `pitch` above it
    const x = Math.max(-FPM_LIMIT_DRIFT, Math.min(FPM_LIMIT_DRIFT, drift));
    const y = Math.max(pitch - FPM_LIMIT_VERTICAL, Math.min(pitch + FPM_LIMIT_VERTICAL, gamma));
    $scope.FPM.valid = true;
    $scope.FPM.x = x.toFixed(2);
    $scope.FPM.y = y.toFixed(2);
    $scope.FPM.limited = x != drift || y != gamma;
    $scope.FPM.noDrift = angles.driftValid != true;
  }

  // Trend vectors on the speed and altitude tapes: where each will be in six
  // seconds, on the tape scales next to trendVector() below, so the tip of a
  // vector points at the predicted value on its own tape.
  $scope.SpeedTrend = trendVector(NaN, 0, 0);
  $scope.AltitudeTrend = trendVector(NaN, 0, 0);
  const speedRate = createRateFilter();
  var speedTrendSource = "";

  function updateSpeedTrend(situation) {
    // A ground speed without a fix is failed (RB-HLR-SPD-230), and so is its
    // trend; a change of source is a step, not an acceleration: start again
    const source = situation.SpeedSource ?? "GS";
    const speed = pilotDisplayedSpeedFromKT(situation.SpeedKt);
    const failed = !isFinite(speed) || (source == "GS" && !(situation.GPSFixQuality > 0));
    if(failed || source != speedTrendSource) {
      speedRate.reset();
      speedTrendSource = source;
    }
    if(failed) {
      $scope.SpeedTrend = trendVector(NaN, 0, 0);
      return;
    }
    const rate = speedRate(speed, Date.now());
    $scope.SpeedTrend = trendVector(rate === undefined ? NaN : rate * TREND_SECONDS,
                                    SPEED_TAPE_CQMIN_PER_UNIT, SPEED_TREND_BLANK);
  }

  function updateAltitudeTrend(situation) {
    // Only while the tape itself is current (RB-HLR-ALT-070). The rate is the one the
    // VSI strip beside it shows: the barometric one the daemon smooths, or the GPS one
    // with a barometer that gives no rate ($PGRMZ)
    const vs = $scope.Altimeter.valid ? globalVerticalSpeedFpm(situation) : undefined;
    $scope.AltitudeTrend = trendVector(vs === undefined ? NaN : vs * TREND_SECONDS / 60,
                                       ALTITUDE_TAPE_CQMIN_PER_FT, ALTITUDE_TREND_BLANK);
  }

  // Selected altitude (the altitude bug, docs/tech-debt/voice-alerts.md step 4b): a
  // magenta bug on the altitude tape, parked at the end of the tape while the altitude
  // is off its scale, and its value above the tape. 0 is off. It is kept by
  // servicesituation.js on the daemon's bridge (selected_altitude_ft), where the ALTSEL
  // callout reads it, so every display shows the same one.
  //   knob: PREV / NEXT -100 / +100 ft, TAP set to the present altitude, or off
  //   touch: - and + beside the value, the value itself as TAP
  $scope.SelAlt = { "set": false, "value": 0, "text": "----", "top": "50%", "parked": false };
  function updateSelectedAltitude(situation) {
    placeSelectedAltitude(situation.SelectedAltitudeFt > 0 ? situation.SelectedAltitudeFt : 0);
  }
  // A press shows at once, without waiting for the next situation frame
  function placeSelectedAltitude(value) {
    const offset = (value - $scope.Altimeter.altitude) * ALTITUDE_TAPE_CQMIN_PER_FT;
    const shown = Math.max(-SELALT_BUG_MAX_CQMIN, Math.min(SELALT_BUG_MAX_CQMIN, offset));
    $scope.SelAlt = {
      "set": value > 0,
      "value": value,
      "text": value > 0 ? String(value) : "----",
      "top": "calc(50% - " + shown.toFixed(2) + "cqmin)",
      "parked": shown != offset
    };
  }
  function selectedAltitudeSet(value) {
    placeSelectedAltitude(value);
    dispatchEvent(new CustomEvent("SituationUpdatedByPilot", { detail: { SelectedAltitudeFt: value } }));
  }
  // A step from off starts from the present altitude; 100 ft steps on the hundreds
  $scope.selAltStep = (direction) => {
    if(!$scope.SelAlt.set && !$scope.Altimeter.valid) {
      return; // nothing to start from
    }
    const base = $scope.SelAlt.set ? $scope.SelAlt.value : selectedAltitudeRound($scope.Altimeter.altitude);
    const value = selectedAltitudeRound(base) + direction * SELALT_STEP_FT;
    selectedAltitudeSet(Math.max(SELALT_MIN_FT, Math.min(SELALT_MAX_FT, value)));
  };
  // TAP: on, at the present altitude, or off; with no altitude it stays off
  $scope.selAltTap = () => {
    if($scope.SelAlt.set) {
      selectedAltitudeSet(0);
    }
    else if($scope.Altimeter.valid) {
      selectedAltitudeSet(Math.max(SELALT_MIN_FT, Math.min(SELALT_MAX_FT, selectedAltitudeRound($scope.Altimeter.altitude))));
    }
  };
  // The knob reaches only the routed plate (SixPackInstrument), never a copy
  // inside the sixpack or the synthetic view
  $scope.knob = (key) => {
    switch (key) {
      case KEYPAD_MAPPING_PREV:
        $scope.selAltStep(-1);
        break;
      case KEYPAD_MAPPING_NEXT:
        $scope.selAltStep(1);
        break;
      case KEYPAD_MAPPING_TAP:
        $scope.selAltTap();
        break;
    }
  };

  if($scope.$parent.hasOwnProperty("$parent")
    && $scope.$parent.$parent.hasOwnProperty("instruments")) {
    $scope.Attitude.standalone = false;
    // Transparent marks-only mode over the synthetic view (host entry: overlay: true)
    $scope.Attitude.overlay = $scope.instrument?.overlay === true;
  }

  $scope.updateSituation = (situation) => {
    // Refresh filtering is already applied before invoking this method
    $scope.Attitude.pitchTop = (situation.AHRSPitch) + "%";
    $scope.Attitude.pitchOrigin = "50% " + situation.AHRSPitch + "%";
    $scope.Attitude.rollDegree = -situation.AHRSRoll + "deg";
    $scope.Attitude.chevrons = globalPitchChevrons(situation.AHRSPitch, $scope.Attitude.chevrons);
    updateSlipSkid(situation.AHRSSlipSkid);
    // The setting the altimeter is on, derived or dialled, from servicesituation.js
    $scope.Altimeter.QNH = parseInt(situation.QNH);
    // The altitude box beside it: the barometric altitude on that setting, never the
    // GPS one (RB-HLR-ALT-140), and --- in red while the barometer is not current
    // (RB-HLR-ALT-070); the tape holds where it was
    $scope.Altimeter.valid = situation.BaroValid === true;
    if($scope.Altimeter.valid) {
      $scope.Altimeter.altitude = parseInt(situation.BaroPressureAltitude + 27 * (situation.QNH - 1013.25));
      $scope.Altimeter.text = String($scope.Altimeter.altitude);
    }
    else {
      $scope.Altimeter.text = "---";
    }
    $scope.Altimeter.AutoQNH = situation.AutoQNH;
    updateFailures(situation);
    updateVariometer(situation);
    // Tape and ticks are in the pilot's unit (aircraft.json) like the speed
    // gauge; the source (IAS or GS) is resolved by servicesituation.js
    $scope.Speed.speed = parseInt(pilotDisplayedSpeedFromKT(situation.SpeedKt ?? 0));
    $scope.Speed.sourceName = situation.SpeedSource ?? "GS";
    $scope.Speed.unit = window.aircraftData?.units?.speed ?? "KMH";
    // The GPS track and nothing else, labelled TRK, so there is no change of source
    // to hide (RB-HLR-HDG-070). Below 3 kt the daemon holds the last track
    // (RB-HLR-SIT-050), and it is shown held: owner decision of 2026-11-25.
    $scope.Heading.sourceName = "TRK";
    if($scope.Heading.valid) {
      $scope.Heading.heading = parseInt(situation.GPSTrueCourse);
    }
    $scope.Heading.text = $scope.Heading.valid == true ? String($scope.Heading.heading) : "---";
    updateTurnRate(situation);
    updateCourseBug();
    updateWind(situation);
    // Only the full attitude plate draws these: the six-pack ball is too small,
    // and over the synthetic view the pitch scale is the camera's, not 1 %/deg
    // (the synthetic view draws its own marker in the scene)
    if($scope.Attitude.standalone == true) {
      updateFlightPathMarker(situation);
      updateSpeedTrend(situation);
      updateAltitudeTrend(situation);
      updateSelectedAltitude(situation);
    }
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }   
}
function SixPackInstrumentAltimeter($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "altimeter");

  $scope.Altimeter = {
    "altitude": 0,
    "AutoQNH": true,
    "altimeterDegreeM": "90deg",
    "altimeterDegreeC": "90deg",
    "BaroPressureAltitude":-1,
    "fail": ""
  };

  $scope.updateSituation = (situation) => {
    // A new QNH or AUTO redraws too: on the ground the baro altitude does not change, and the
    // needle and the AUTO label would wait for a climb
    const drawn = situation.BaroPressureAltitude + "|" + situation.QNH + "|" + situation.AutoQNH + "|" + situation.BaroStatus;
    if($scope.altimeterDrawn == drawn){
      return;
    }
    $scope.altimeterDrawn = drawn;
    // A barometer that has stopped is crossed out BARO FAIL, a unit with none - or
    // with only the ADS-B estimate - NO BARO; the needles hold and the GPS altitude
    // under them stays (RB-HLR-ALT-070, RB-HLR-ALT-130)
    $scope.Altimeter.fail = situation.BaroStatus == "ok" ? ""
                          : (situation.BaroStatus == "stale" ? "BARO FAIL" : "NO BARO");
    $scope.Altimeter.AutoQNH = situation.AutoQNH;
    $scope.Altimeter.GPSAltitudeMSL = parseInt(situation.GPSAltitudeMSL);
    $scope.Altimeter.QNH = parseInt(situation.QNH);
    if($scope.Altimeter.fail != "") {
      return;
    }
    $scope.BaroPressureAltitude = situation.BaroPressureAltitude;
    $scope.Altimeter.altitude = parseInt(situation.BaroPressureAltitude+27*(situation.QNH-1013.25));
    $scope.Altimeter.altimeterDegreeC = (90 + (360.0 * ($scope.Altimeter.altitude / 1000) / 10.0)) + "deg";
    $scope.Altimeter.altimeterDegreeM = (90 + (360.0 * ($scope.Altimeter.altitude % 1000) / 1000.0)) + "deg";

  };

  // The pilot's QNH, one hPa a step; it holds until AUTO again.
  // The pilot cannot dial outside QNH_MIN..QNH_MAX hPa: a step past a limit stays on the
  // limit, and a step from an AUTO value outside the range lands on the nearest limit.
  // Same window as RB-09 ($RBAIR, main/slavenmeadisplay.go), so a pilot QNH always reaches it.
  const QNH_MIN = 850;
  const QNH_MAX = 1100;
  $scope.qnhStep = (direction) => {
    $scope.Altimeter.QNH = Math.min(QNH_MAX, Math.max(QNH_MIN, $scope.Altimeter.QNH + direction));
    $scope.Altimeter.AutoQNH = false;
    const proxy = new CustomEvent("SituationUpdatedByPilot", { detail: {QNH:$scope.Altimeter.QNH,AutoQNH:false} });
    dispatchEvent(proxy);
  };

  // AUTO: services/servicesituation.js derives the QNH from the GPS while level
  $scope.qnhAuto = () => {
    const proxy = new CustomEvent("SituationUpdatedByPilot", { detail: {AutoQNH:true} });
    dispatchEvent(proxy);
  };

  $scope.fabClick = (direction, item, browserEvent) => {
    console.log(direction + " " + item + " " + browserEvent);

    if (direction == "NC") {
      $scope.qnhStep(1);
    }
    if (direction == "SC") {
      $scope.qnhStep(-1);
    }
    if (direction == "C") {
      $scope.qnhAuto();
    }
  };

  // The knob, the same three actions: PREV -1 hPa, NEXT +1 hPa, TAP AUTO
  // (docs/tech-debt/keypad-page-navigation.md 3.4, a direct page)
  $scope.knob = (key) => {
    switch (key) {
      case KEYPAD_MAPPING_PREV:
        $scope.qnhStep(-1);
        break;
      case KEYPAD_MAPPING_NEXT:
        $scope.qnhStep(1);
        break;
      case KEYPAD_MAPPING_TAP:
        $scope.qnhAuto();
        break;
    }
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }   
}
// Turn coordinator wing: standard rate (3 deg/s, 360 deg in 2 minutes) puts the
// wing on the "2 MIN." mark of TurnSlip.png, as on the real instrument. The mark
// was measured from the artwork's pixels (2026-12-07): about the airplane's pivot,
// the dial's own centre (TurnSlip.css), the level marks sit at 0 deg and the
// centroids of the 2 MIN marks at 18.7 and 18.8 deg. Linear, pegged at twice
// standard rate; AHRSTurnRate is + turning right, and a positive CSS rotation is
// clockwise, right wing down. An unknown or Invalid turn rate leaves the wings
// level. RB-02 follows the same rule with its own artwork (19 deg).
const TURNSLIP_MARK_DEGREES = 18.8;
const TURNSLIP_STANDARD_RATE = 3;  // deg/s
function turnslipWingDegrees(rate) {
  if(typeof rate !== "number" || !isFinite(rate) || !globalAHRSValueIsValid(rate)) {
    return 0;
  }
  const peg = 2 * TURNSLIP_MARK_DEGREES;
  return Math.max(-peg, Math.min(peg, rate * TURNSLIP_MARK_DEGREES / TURNSLIP_STANDARD_RATE));
}
function SixPackInstrumentTurnslip($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "turnslip");

  $scope.TurnSlip = {
    "turnDegree": "0deg",
    "ballLeft": "46%",
    "AHRSSlipSkid":0,
    "ballTop": "66%"
  };

  $scope.updateSituation = (situation) => {
    if($scope.AHRSSlipSkid == situation.AHRSSlipSkid && $scope.AHRSTurnRate == situation.AHRSTurnRate){
      return;
    }
    $scope.AHRSSlipSkid = situation.AHRSSlipSkid;
    $scope.AHRSTurnRate = situation.AHRSTurnRate;
    $scope.TurnSlip.turnDegree = turnslipWingDegrees(situation.AHRSTurnRate) + "deg";
    var skid = -(situation.AHRSSlipSkid);
    if (skid > 30) {
      skid = 30;
    }
    else {
      if (skid < -30) {
        skid = -30;
      }
    }
    $scope.TurnSlip.ballLeft = (46 + 1.0 * skid) + "%";
    $scope.TurnSlip.ballTop = (66 - Math.abs(0.1 * skid)) + "%";
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }   
}
// Damping of the wind readout, shared by the attitude and heading plates.
// servicesituation.js already publishes an averaged or fitted wind
// (windestimator.js); this only eases the steps, when a new fit lands or the
// source changes, over about five seconds. Smoothed as a vector, never as an
// angle: the mean of 359 and 001 is north, not south. Returns a function of
// the situation giving {valid, from (true, degrees), speedKt, estimated}; an
// invalid wind resets it, so the next estimate starts fresh, not out of a
// stale one.
function createWindFilter(tau = 5000 /* ms */) {
  var state = { "x": 0, "y": 0, "time": 0 };
  return function (situation) {
    if(situation.WindValid != true) {
      state.time = 0;
      return { "valid": false };
    }
    const now = Date.now();
    const x = situation.WindSpeed * Math.sin(toRadians(situation.WindDirection));
    const y = situation.WindSpeed * Math.cos(toRadians(situation.WindDirection));
    if(state.time == 0) {
      state.x = x;
      state.y = y;
    } else {
      const alpha = 1 - Math.exp(-(now - state.time) / tau);
      state.x += alpha * (x - state.x);
      state.y += alpha * (y - state.y);
    }
    state.time = now;
    return {
      "valid": true,
      "from": (toDegrees(Math.atan2(state.x, state.y)) + 360) % 360,
      "speedKt": Math.sqrt(state.x * state.x + state.y * state.y),
      "estimated": situation.WindSource == "gs"
    };
  };
}

// A direction as a pilot reads it, three digits. North reads 360, like a
// METAR or a runway: 000 is calm, not a direction.
function headingReadout(degrees) {
  const d = Math.round(((degrees % 360) + 360) % 360) % 360;
  return ("00" + (d == 0 ? 360 : d)).slice(-3);
}

// Flight path marker (FPM): where the aircraft is going, not where it points.
// Vertically the flight path angle, atan(vertical speed / ground speed), from
// the GPS alone so the two speeds share one clock; laterally the drift angle,
// the GPS track less the true heading (magnetometer heading + variation).
// Shared by the attitude plate and the synthetic view.
const FPM_MIN_GROUND_SPEED_KT = 30;  // below this: taxi and the GPS angles are noise
const FPM_GROUND_SPEED_HYSTERESIS_KT = 5;

// Whether the ground speed is high enough for a flight path, with a band so
// the marker does not blink around the limit. `shown` is the state on screen.
function fpmGroundSpeedGate(groundSpeedKt, shown) {
  if(!isFinite(groundSpeedKt)) {
    return false;
  }
  const limit = shown === true ? FPM_MIN_GROUND_SPEED_KT
                               : FPM_MIN_GROUND_SPEED_KT + FPM_GROUND_SPEED_HYSTERESIS_KT;
  return groundSpeedKt >= limit;
}

// The two angles of the flight path in degrees, or valid: false. `drift` is
// positive when the track is right of the nose; `gamma` positive climbing.
// No fix, no track or vertical speed: not valid. No heading (an invalid
// AHRSMagHeading means "heading not available") or no variation: the flight
// path angle alone, driftValid false and drift 0. The ground speed gate is the
// caller's, it needs the state on screen.
function fpmAngles(situation) {
  if(!(situation.GPSFixQuality > 0) || !isFinite(situation.GPSTrueCourse)
     || !isFinite(situation.GPSVerticalSpeed) || !(situation.GPSGroundSpeed > 0)) {
    return { "valid": false };
  }
  // GPSVerticalSpeed is ft/s, the ground speed kt: 1 kt is 1.68781 ft/s
  const gamma = toDegrees(Math.atan2(situation.GPSVerticalSpeed, situation.GPSGroundSpeed * 1.68781));
  if(!globalAHRSValueIsValid(situation.AHRSMagHeading) || situation.MagneticVariationValid !== true) {
    return { "valid": true, "driftValid": false, "drift": 0, "gamma": gamma };
  }
  const trueHeading = situation.AHRSMagHeading + situation.MagneticVariation;
  const drift = ((((situation.GPSTrueCourse - trueHeading + 180) % 360) + 360) % 360) - 180;
  return { "valid": true, "driftValid": true, "drift": drift, "gamma": gamma };
}

// First order low-pass on the irregular clock of the situation frames (100 ms
// to 1 s apart). tau in ms; a gap longer than `gap` ms or reset() starts again
// from the next value, so a stale state is never blended into a fresh one.
function createLowPass(tau, gap = 3000) {
  var state = { "value": 0, "time": 0 };
  const filter = function (value, now) {
    if(state.time == 0 || now - state.time > gap || now < state.time) {
      state.value = value;
    } else {
      state.value += (1 - Math.exp(-(now - state.time) / tau)) * (value - state.value);
    }
    state.time = now;
    return state.value;
  };
  filter.reset = function () { state.time = 0; };
  return filter;
}

// Rate of change per second of a noisy value: the value is smoothed first,
// its derivative then smoothed again, so a GPS speed that steps once a second
// inside 10 Hz frames gives a steady rate, not a spike a second. Undefined
// until two samples have been seen; a gap or reset() starts again.
function createRateFilter(tauValue = 1000, tauRate = 1500, gap = 3000) {
  var state = { "value": 0, "rate": 0, "time": 0, "ready": false };
  const filter = function (value, now) {
    if(state.time == 0 || now - state.time > gap || now < state.time) {
      state.value = value;
      state.rate = 0;
      state.ready = false;
      state.time = now;
      return undefined;
    }
    if(now == state.time) {
      return state.ready ? state.rate : undefined;
    }
    const dt = now - state.time;
    const previous = state.value;
    state.value += (1 - Math.exp(-dt / tauValue)) * (value - state.value);
    const raw = (state.value - previous) / (dt / 1000);
    state.rate = state.ready ? state.rate + (1 - Math.exp(-dt / tauRate)) * (raw - state.rate) : raw;
    state.ready = true;
    state.time = now;
    return state.rate;
  };
  filter.reset = function () { state.time = 0; state.ready = false; };
  return filter;
}

// A trend vector on a tape: a bar from the pointer line (50 % of the plate's
// height) to where the value will be in TREND_SECONDS at the present rate,
// up for a rise. `change` is the predicted change in tape units,
// `cqminPerUnit` the tape scale; the bar stops at TREND_MAX_CQMIN with an
// arrowhead, like the turn rate vector. Shorter than `blank` units it is not
// shown, so a steady value leaves a bare tape.
const TREND_SECONDS = 6;
const TREND_MAX_CQMIN = 30;
// The tape scales: the speed tape moves 0.6cqmin per unit and the altitude tape
// 0.3cqmin per foot (their translateY in attitude.html). The synthetic view has
// no tapes but draws its vectors at the same length, so a trend reads the same
// on both pages (synthview.js updateTrendVectors).
const SPEED_TAPE_CQMIN_PER_UNIT = 0.6;
// Letters of the V-speeds beside a tape: the height of a line, and how many side by side
const VSPEED_LINE_CQMIN = 3.6;
const VSPEED_COLUMNS = 3;
const ALTITUDE_TAPE_CQMIN_PER_FT = 0.3;
const SPEED_TREND_BLANK = 2;      // pilot units in six seconds
// The altitude vector is the vertical speed over six seconds, blanked where the
// attitude plate's VSI digits are (VSI_DIGITS_FROM, 100 fpm): 10 ft in six seconds
const ALTITUDE_TREND_BLANK = 100 * TREND_SECONDS / 60;
// Selected altitude: the bug parks this far from the pointer line, the ends of the
// visible tape (the VSI strip, 18 % to 82 %); the pilot sets it in 100 ft steps
const SELALT_BUG_MAX_CQMIN = 30;
const SELALT_STEP_FT = 100;
const SELALT_MIN_FT = 100;
const SELALT_MAX_FT = 30000;
function selectedAltitudeRound(feet) {
  return Math.round(feet / SELALT_STEP_FT) * SELALT_STEP_FT;
}
function trendVector(change, cqminPerUnit, blank) {
  if(!isFinite(change) || Math.abs(change) < blank) {
    return { "valid": false, "top": "50%", "height": "0cqmin", "pegged": false, "up": true };
  }
  const length = Math.min(TREND_MAX_CQMIN, Math.abs(change) * cqminPerUnit);
  const up = change > 0;
  return {
    "valid": true,
    "top": up ? "calc(50% - " + length.toFixed(2) + "cqmin)" : "50%",
    "height": length.toFixed(2) + "cqmin",
    "pegged": Math.abs(change) * cqminPerUnit > TREND_MAX_CQMIN,
    "up": up
  };
}

// The directional gyro plate. A magnetic compass card turned by the selected
// source (TAP or the centre zone cycles GPS > GYRO > MAG), with every source
// shown on it at once as a coloured mark, as a G5 shows the GPS track as a
// magenta diamond:
//   MAG   white triangle on the rim   AHRSMagHeading, already magnetic
//   GYRO  cyan triangle on the rim    AHRSGyroHeading, aligned to the GPS track: true
//   TRK   magenta diamond inside      GPSTrueCourse, true
// The two true ones are turned magnetic with the variation from
// /settings/deviation.json (variation.js, East positive: magnetic = true -
// variation), which the plate shows as VAR. Outside the grid there is none:
// the magnetometer addon's OFFSET FROM GPS TRACK then makes the compass a true
// one, so the card stays one reference and says TRUE.
// The wind arrow sits on the rim where the wind comes from and points at the
// aircraft, turning with the card; the readout gives it magnetic, like a
// tower, with its head/tail and cross components against the nose.
function SixPackInstrumentHeading($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "heading");

  // Below this the GPS track is noise: a G5 drops its track diamond too
  const TRACK_MIN_SPEED_KT = 5;
  const SOURCES = ["GPS", "GYRO", "MAG"];

  function mark() {
    return { "valid": false, "deg": "0deg" };
  }
  $scope.Heading = {
    "heading": 0,       // magnetic (or true, see reference), what the card shows
    "card": "0deg",
    "text": "---",
    "valid": false,
    "fail": "",         // why the plate has the red X, "" for none
    "sourceName": "GYRO",
    "reference": "MAG", // "TRUE" without a variation
    "marks": { "GPS": mark(), "GYRO": mark(), "MAG": mark() }
  };
  $scope.Variation = { "valid": false, "text": "VAR ---" };
  $scope.Wind = {
    "valid": false,
    "direction": "---°",
    "speed": "--",
    "unit": "",
    "estimated": false,
    "arrowDegree": "0deg",
    "showArrow": false,
    "head": "",
    "cross": ""
  };
  const windFilter = createWindFilter();

  function wrap360(a) {
    return ((a % 360) + 360) % 360;
  }
  // An angle off the lubber line, the short way round
  function offLubber(a) {
    return (wrap360(a - $scope.Heading.heading + 180) - 180).toFixed(1) + "deg";
  }
  // A wind component with the arrow it pushes along, none when there is none
  function component(value, positive, negative) {
    return value == 0 ? "0" : (value > 0 ? positive : negative) + Math.abs(value);
  }

  // Every source on the card's reference, undefined when it has nothing to say
  function sourceHeadings(situation, variation) {
    const track = situation.GPSFixQuality > 0 && situation.GPSGroundSpeed >= TRACK_MIN_SPEED_KT
               && isFinite(situation.GPSTrueCourse);
    return {
      "MAG": globalAHRSValueIsValid(situation.AHRSMagHeading)
        ? wrap360(situation.AHRSMagHeading) : undefined,
      "GYRO": globalAHRSValueIsValid(situation.AHRSGyroHeading)
        ? wrap360(situation.AHRSGyroHeading - variation) : undefined,
      "GPS": track ? wrap360(situation.GPSTrueCourse - variation) : undefined
    };
  }

  // The red X is for MAG only: the track and the gyro have nothing to say whenever the
  // aircraft stands still, which is not a failure (RB-HLR-HDG-110)
  function magneticFailure(situation) {
    const m = situation.Magnetometer;
    if(m?.Calibrating === true) {
      return "MAG CALIBRATING";
    }
    // No envelope, and a sensor that has given a field: it only needs its calibration
    if(m && !(m.MagMaxX > m.MagMinX && m.MagMaxY > m.MagMinY && m.MagMaxZ > m.MagMinZ)
         && (m.X != 0 || m.Y != 0 || m.Z != 0)) {
      return "MAG NOT CALIBRATED";
    }
    return "NO MAG HEADING";
  }

  function updateVariation(situation) {
    $scope.Variation.valid = situation.MagneticVariationValid === true;
    $scope.Heading.reference = $scope.Variation.valid ? "MAG" : "TRUE";
    if($scope.Variation.valid == false) {
      $scope.Variation.text = "VAR --- TRUE";
      return 0;
    }
    const v = situation.MagneticVariation;
    const shown = Math.round(Math.abs(v));
    $scope.Variation.text = "VAR " + shown + "°" + (shown == 0 ? "" : (v > 0 ? "E" : "W"));
    return v;
  }

  function updateWind(situation, variation, nose) {
    $scope.Wind.unit = window.aircraftData?.units?.speed ?? "KMH";
    const wind = windFilter(situation);
    if(wind.valid != true) {
      $scope.Wind.valid = false;
      $scope.Wind.showArrow = false;
      return;
    }
    const from = wrap360(wind.from - variation);
    const speed = Math.round(pilotDisplayedSpeedFromKT(wind.speedKt));
    $scope.Wind.valid = true;
    $scope.Wind.direction = headingReadout(from) + "°";
    $scope.Wind.speed = speed;
    $scope.Wind.estimated = wind.estimated;
    // Calm has no direction to point at
    $scope.Wind.showArrow = speed > 0;
    $scope.Wind.arrowDegree = offLubber(from);
    if(nose === undefined) {
      $scope.Wind.head = "";
      $scope.Wind.cross = "";
      return;
    }
    // Arrows the way each component pushes the aircraft: a headwind down
    // the screen, a wind from the right to the left
    const off = toRadians(from - nose);
    const head = Math.round(pilotDisplayedSpeedFromKT(wind.speedKt * Math.cos(off)));
    const cross = Math.round(pilotDisplayedSpeedFromKT(wind.speedKt * Math.sin(off)));
    $scope.Wind.head = component(head, "▼", "▲");
    $scope.Wind.cross = component(cross, "◀", "▶");
  }

  $scope.updateSituation = (situation) => {
    // Without a fix there is no track, as before: GPS gives way to the gyro
    if($scope.Heading.sourceName == "GPS" && !(situation.GPSFixQuality > 0)) {
      $scope.Heading.sourceName = "GYRO";
    }
    const variation = updateVariation(situation);
    const headings = sourceHeadings(situation, variation);
    const primary = headings[$scope.Heading.sourceName];
    $scope.Heading.valid = primary !== undefined;
    if($scope.Heading.valid) {
      $scope.Heading.heading = primary;
      $scope.Heading.card = (-primary).toFixed(1) + "deg";
      $scope.Heading.text = headingReadout(primary);
    } else {
      // The card holds where it was; the digits say it is not current
      $scope.Heading.text = "---";
    }
    $scope.Heading.fail = !$scope.Heading.valid && $scope.Heading.sourceName == "MAG" ? magneticFailure(situation) : "";
    SOURCES.forEach(name => {
      const m = $scope.Heading.marks[name];
      m.valid = headings[name] !== undefined;
      if(m.valid) {
        m.deg = offLubber(headings[name]);
      }
    });
    // The nose for the wind components: the compass, else the gyro, else the track
    const nose = headings.MAG ?? headings.GYRO ?? headings.GPS;
    updateWind(situation, variation, nose);
  };
  $scope.fabClick = (direction, item, browserEvent) => {
    if (direction == "C") {
      const i = SOURCES.indexOf($scope.Heading.sourceName);
      $scope.Heading.sourceName = SOURCES[(i + 1) % SOURCES.length];
    }
  };

  // The knob: TAP cycles the heading source, as the centre touch zone does. No heading bug
  // exists to turn, so PREV and NEXT stay inert (docs/tech-debt/keypad-page-navigation.md 3.4)
  $scope.knob = (key) => {
    if (key == KEYPAD_MAPPING_TAP) {
      $scope.fabClick("C");
    }
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }
}
function SixPackInstrumentVariometer($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "variometer");
  $scope.Variometer = {
    "valid": true,
    "varioDegree": "0deg",
    "source": ""   // BARO or GPS, "" without a vertical speed
  };

  // The same source as the attitude plate's strip (RB-HLR-ALT-200): the barometric
  // rate while the barometer is current, else the GPS rate; with neither the needle
  // holds and the gauge is crossed out. The label names the source (RB-HLR-ALT-280).
  // The needle stops at full scale: past it the dial reads the other way (RB-HLR-ALT-290)
  $scope.updateSituation = (situation) => {
    const shown = globalVerticalSpeed(situation);
    $scope.Variometer.valid = shown !== undefined;
    $scope.Variometer.source = shown?.source ?? "";
    if($scope.Variometer.valid) {
      $scope.Variometer.varioDegree = Math.max(-2000, Math.min(2000, shown.fpm)) / 2000 * 180 + "deg";
    }
  };
  if(window.situation !== undefined) {
    $scope.updateSituation(window.situation);
  }   
}

function SixPackInstrument($rootScope, $scope, $state, $http, $interval, name) {

  if (!$rootScope.hasOwnProperty("test")) {
    $rootScope.test = 0;
  }
  console.log("rootScope.Test: " + $rootScope.test++);
  if (!$scope.hasOwnProperty("test")) {
    $scope.test = 0;
  }
  console.log("scope.Test: " + $scope.test++);
  /*****************************************************
   *  Controller routines
   */
  $state.get(name).onEnter = function () {
    console.log("onEnter" + name);
  };

  $state.get(name).onExit = function () {
    console.log("onExit" + name);
    removeEventListener("keypad", keypadEventListener);
    removeEventListener("SituationUpdated", situationUpdateEventListener);

  };

  console.log("Controller " + name);




  function controllerNameByName(val) {
    return "SixPackInstrument" + String(val).charAt(0).toUpperCase() + String(val).slice(1);
  }




  /*****************************************************
   *  Keypad Management
   */

  function keypadEventListener(event) {
    if (($scope === undefined) || ($scope === null) || $state.current.controller != controllerNameByName(name)) {
      removeEventListener("keypad", keypadEventListener);
      return; // we are getting called once after clicking away from the status page
    }

    if ($scope.keypadKnobTimerRemovePopup === undefined) {
    }
    else {
      // user is changing screen
      return;
    }
    // A plate with something to operate defines $scope.knob(key); the others leave the keys
    // inert. Only the routed plate gets here: the copy inside the sixpack fails the check above
    if (typeof $scope.knob === "function") {
      $scope.$apply(() => $scope.knob(event.key));
    }
  }

  $scope.situation = {};

  $scope.updateSituation = (situation) => {

  };


  // ************
  function situationUpdateEventListener(event) {
    if (($scope === undefined) || ($scope === null) || $state.current.controller != controllerNameByName(name)) {
      console.log($state.current.controller + "!=" + controllerNameByName(name));
      removeEventListener("SituationUpdated", situationUpdateEventListener);
      return; // we are getting called once after clicking away from the status page
    }
    var situation = event.detail;
    // Filter to avoid blow up CPU
    /*
    const oldSituation = $scope.situation;
    const newSituation = situation;
    const ahrsThreshold = 1;
    const altitudeThreshold = 50 / 3.2808;
    const requireRefresh = globalCompareSituationsIfNeedRefresh(oldSituation, newSituation, ahrsThreshold, altitudeThreshold);
    */
    // Service is already protecting the update
    const requireRefresh = true;
    if (requireRefresh == true) {
      $scope.receiveSituation(situation);
      $scope.situation = situation;
      $scope.$apply(); // trigger any needed refreshing of data
    }
  }



  $scope.gpsNoFix = !(window.situation?.GPSFixQuality > 0);
  // Every situation an instrument gets, routed or embedded: an embedded copy (sixpack,
  // synthetic view, autopilot) drops the listener above and is fed by its parent, so the
  // NO GPS FIX state must come with the data. It used to be set by the listener only, and
  // the six-pack kept the cross of a boot without a fix until the page was changed
  // (2026-11-28 flight).
  $scope.receiveSituation = function (situation) {
    $scope.gpsNoFix = !(situation.GPSFixQuality > 0);
    $scope.updateSituation(situation);
  };
  addEventListener("keypad", keypadEventListener);
  addEventListener("SituationUpdated", situationUpdateEventListener);
  $scope.$on("$destroy", function () {
    removeEventListener("keypad", keypadEventListener);
  });

  // Inject route on the parent if any

  if ($scope.hasOwnProperty("$parent") && $scope.$parent.hasOwnProperty("$parent") && $scope.$parent.$parent.hasOwnProperty("instruments")) {
    for (var index = 0; index < $scope.$parent.$parent.instruments.length; index++) {
      if ($scope.$parent.$parent.instruments[index].name == name) {
        $scope.$parent.$parent.instruments[index].pointer = $scope;
      }
    }

  }
};



function SixPackInstrumentSixpack($rootScope, $scope, $state, $http, $interval) {
  SixPackInstrument($rootScope, $scope, $state, $http, $interval, "sixpack");


  $scope.instruments = [
    { "url": "plates/speed.html", "ctrl": SixPackInstrumentSpeed, pointer: null, "name": "speed" },
    { "url": "plates/attitude.html", "ctrl": SixPackInstrumentAttitude, pointer: null, "name": "attitude" },
    { "url": "plates/altimeter.html", "ctrl": SixPackInstrumentAltimeter, pointer: null, "name": "altimeter" },
    { "url": "plates/turnslip.html", "ctrl": SixPackInstrumentTurnslip, pointer: null, "name": "turnslip" },
    { "url": "plates/heading.html", "ctrl": SixPackInstrumentHeading, pointer: null, "name": "heading" },
    { "url": "plates/variometer.html", "ctrl": SixPackInstrumentVariometer, pointer: null, "name": "variometer" }
  ];

  $scope.updateSituation = (situation) => {
    $scope.instruments.forEach(element => {
      if (element.pointer != null) {
        element.pointer.receiveSituation(situation);
      }
    });
  };
}
/**
 * This file is part of RB.
 *
 * Copyright (C) 2026 XIAPROJECTS SRL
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
 *
 * Disclaimers addon: regulatory notices, conditions of use, licences and
 * attributions. The text is static, in addons/disclaimers.html, which the
 * web portal shows as well (#/disclaimers, without this controller).
 *
 * The knob: every section heading is a stop (data-keypad="tap"), so PREV and
 * NEXT step through the sections and scroll each one onto the glass. TAP on
 * a heading does nothing.
 */

angular.module('appControllers').controller('DisclaimersCtrl', DisclaimersCtrl);

function DisclaimersCtrl($rootScope, $scope, $state, $http, $interval) {

    const name = "disclaimers";

    $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    $state.get(name).onEnter = function () {
        console.log("onEnter" + name);
    };

    $state.get(name).onExit = function () {
        console.log("onExit" + name);
    };
}

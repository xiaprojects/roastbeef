/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	This source is part of the project RB:
	01 -> Display with Synthetic vision, Autopilot and ADSB
	02 -> Display with SixPack
	03 -> Display with Autopilot, ADSB, Radio, Flight Computer
	04 -> Display with EMS: Engine monitoring system
	05 -> Display with Stratux BLE Traffic
	06 -> Display with Android 6.25" 7" 8" 10" 10.2"

	Community edition will be free for all builders and personal use as defined by the licensing model
	Dual licensing for commercial agreement is available
	Please join Discord community

	ems.go: Engine Management System Interface
*/

package main

import (
	"log"
	"sync"
	"time"
)

type BridgeStratuxPlugin struct {
	StratuxPlugin
	bridgeFloatData  map[string]float32
	// bridgeFloatChanged is the stratux clock of the last change of each float key. A
	// repeat of the same value does not move it. Guarded by bridgeDataMutex.
	bridgeFloatChanged map[string]time.Time
	bridgeStringData map[string]string
	bridgeDataMutex  *sync.Mutex
}

// Data Logger
type BridgeFloatDataLogger struct {
	Clock       time.Time
	SensorName  string
	SensorValue float32
}

var addonsBridge = BridgeStratuxPlugin{}

func (bridgeInstance *BridgeStratuxPlugin) InitFunc() bool {
	log.Println("Entered Bridge init() ...")
	bridgeInstance.Name = "Unix Socket"
	bridgeInstance.bridgeDataMutex = &sync.Mutex{}
	bridgeInstance.bridgeFloatData = make(map[string]float32)
	bridgeInstance.bridgeFloatChanged = make(map[string]time.Time)
	bridgeInstance.bridgeStringData = make(map[string]string)

	return true
}

// setFloats is what a POST to /bridge/float does, for the code inside this daemon:
// store the values, log the ones that changed and, if any did, send the whole map to
// every /bridge/float/ws client. Unchanged values reach nobody, so repeating is harmless.
func (bridgeInstance *BridgeStratuxPlugin) setFloats(values map[string]float32) {
	bridgeInstance.bridgeDataMutex.Lock()
	defer bridgeInstance.bridgeDataMutex.Unlock()
	changed := false
	for key, value := range values {
		if prevValue, hasExistingValue := bridgeInstance.bridgeFloatData[key]; hasExistingValue && prevValue == value {
			continue
		}
		bridgeInstance.bridgeFloatData[key] = value
		if bridgeInstance.bridgeFloatChanged == nil {
			bridgeInstance.bridgeFloatChanged = make(map[string]time.Time)
		}
		if stratuxClock != nil {
			bridgeInstance.bridgeFloatChanged[key] = stratuxClock.Time
		}
		changed = true
		logBridgeFloat(BridgeFloatDataLogger{time.Now(), key, value}) // also a first reading, or the replay starts without it
	}
	if changed {
		bridgeFloatUpdate.SendJSON(bridgeInstance.bridgeFloatData)
	}
}

func (bridgeInstance *BridgeStratuxPlugin) ShutdownFunc() bool {
	log.Println("Entered EMS shutdown() ...")
	return true
}

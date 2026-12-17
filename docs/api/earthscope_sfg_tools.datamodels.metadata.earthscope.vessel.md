# vessel

`earthscope_sfg_tools.datamodels.metadata.earthscope.vessel`

Vessel metadata model and supporting equipment/sensor sub-models.

## class `AcousticTransceiver`

Acoustic transceiver (modem electronics) used to drive the transducer.

**Fields**

| Name | Type | Description |
|---|---|---|
| `type` | `str` |  |
| `serialNumber` | `str` |  |
| `frequency` | `str` | The frequency of the transceiver, e.g MF/LMF |
| `start` | `datetime` |  |
| `triggerDelay` | `Union` | The trigger delay in seconds |
| `delayIncludedInTWTT` | `Union` | Whether the delay is included in the TWTT |
| `end` | `Union` | The end date of the transceiver usage |

## class `AcousticTransducer`

Acoustic transducer (transmit/receive element) deployed on the vessel.

**Fields**

| Name | Type | Description |
|---|---|---|
| `type` | `str` |  |
| `serialNumber` | `str` |  |
| `frequency` | `str` |  |
| `start` | `datetime` |  |
| `end` | `Union` |  |

## class `AtdOffset`

The offset of the transducer from the GNSS antenna

**Fields**

| Name | Type | Description |
|---|---|---|
| `serialNumber` | `Union` | The transducer serial number associated with the offset |
| `x` | `float` | X offset: Relative position of the transducer to the GNSS antenna |
| `y` | `float` | Y offset: Relative position of the transducer to the GNSS antenna |
| `z` | `float` | Z offset: Relative position of the transducer to the GNSS antenna |

## class `EquipmentType`

Identifiers for vessel equipment collections (used for generic CRUD).

## class `GnssAntenna`

GNSS antenna mounted on the vessel for a given time interval.

**Fields**

| Name | Type | Description |
|---|---|---|
| `type` | `str` |  |
| `serialNumber` | `str` |  |
| `start` | `datetime` |  |
| `order` | `Union` |  |
| `model` | `Union` |  |
| `radomeSerialNumber` | `Union` |  |
| `end` | `Union` |  |

## class `GnssReceiver`

GNSS receiver installed on the vessel for a given time interval.

**Fields**

| Name | Type | Description |
|---|---|---|
| `type` | `str` |  |
| `serialNumber` | `str` |  |
| `start` | `datetime` |  |
| `satelliteSystem` | `Union` | The satellite systems logged on the receiver |
| `firmwareVersion` | `Union` | The firmware version of the receiver |
| `end` | `Union` |  |
| `elevationCutoff` | `Union` | The elevation cutoff (deg) for the receiver |
| `temperatureStabilization` | `Union` | (none or tolerance in degrees C) |
| `additionalInformation` | `Union` | Any additional information about the receiver |

## class `ImuSensor`

Inertial measurement unit installed on the vessel.

**Fields**

| Name | Type | Description |
|---|---|---|
| `type` | `str` |  |
| `serialNumber` | `str` |  |
| `start` | `datetime` |  |
| `model` | `Union` |  |
| `end` | `Union` |  |

## class `Vessel`

Vessel metadata: identity, deployment dates, and onboard equipment lists.

**Fields**

| Name | Type | Description |
|---|---|---|
| `name` | `str` | The 4 digit name of the vessel |
| `type` | `str` | The type of the vessel. e.g. waveglider |
| `model` | `str` | The model of the vessel |
| `serialNumber` | `Union` |  |
| `start` | `Union` |  |
| `end` | `Union` |  |
| `imuSensors` | `list` |  |
| `atdOffsets` | `list` |  |
| `gnssAntennas` | `list` |  |
| `gnssReceivers` | `list` |  |
| `acousticTransducers` | `list` |  |
| `acousticTransceivers` | `list` |  |

**Methods**

### `Vessel.export_vessel(self, filepath: str)`

Export vessel data to a JSON file.

Parameters
----------
filepath : str
    The path to the JSON file.

### `Vessel.print_json(self)`

Print the vessel data as a JSON string.

### `Vessel.run_equipment(self, serial_number: str, equipment_type: earthscope_sfg_tools.datamodels.metadata.earthscope.vessel.EquipmentType, equipment_metadata: dict, add_new: bool = False, update: bool = False, delete: bool = False)`

Add, update, or delete a survey vessel equipment.

Parameters
----------
serial_number : str
    The serial number of the equipment.
equipment_type : EquipmentType
    The type of the equipment.
equipment_metadata : dict
    The metadata of the equipment.
add_new : bool, optional
    Whether to add a new equipment, by default False.
update : bool, optional
    Whether to update an existing equipment, by default False.
delete : bool, optional
    Whether to delete an existing equipment, by default False.


## `import_vessel(filepath: str) -> earthscope_sfg_tools.datamodels.metadata.earthscope.vessel.Vessel`

Import vessel data from a JSON file.

Parameters
----------
filepath : str
    The path to the JSON file.

Returns
-------
Vessel
    The vessel object.

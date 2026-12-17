# catalogs

`earthscope_sfg_tools.datamodels.metadata.earthscope.catalogs`

Top-level metadata catalogs aggregating sites, networks, and stations.

## class `MetaDataCatalog`

Top-level metadata catalog of all networks and their station sites.

**Fields**

| Name | Type | Description |
|---|---|---|
| `name` | `Union` | The catalog name |
| `networks` | `dict` | Network catalog |
| `info` | `Union` | Optional catalog meta |

**Methods**

### `MetaDataCatalog.show(self)`

Displays an abridged structured representation of the catalog data.

This is displayed in JSON format.

The method organizes the data into a nested dictionary of networks,
stations, campaigns, and surveys.

The resulting dictionary is serialized into a JSON string and printed
with indentation for readability.

Raises
------
AttributeError
    If the object structure does not match the expected attributes.

Examples
--------
>>> catalog_dir = Path("/path/to/catalog/directory")
>>> DATA = Catalog.load_metadata(data_path,name="sfg metadata",info="metadata for sfg")
{
"alaska-shumagins": {
    "IVB1": {
    "name": "2022_A_1049",
    "start": "2022-07-17T13:42:19.870000",
    "end": "2022-07-24T11:18:33.870000",
    "surveys": [
        {
        "survey_id": "2022_A_1049_1",
        "start": "2022-07-17T13:42:19.870000",
        "end": "2022-07-18T11:33:33.870000"
        },
        {
        "survey_id": "2022_A_1049_2",
        "start": "2022-07-18T13:42:19.870000",
        "end": "2022-07-21T11:18:33.870000"
        }
    ]
    },
}
>>>
Outputs the JSON representation of the catalog data to the console.


## class `NetworkData`

A named network of station sites.

**Fields**

| Name | Type | Description |
|---|---|---|
| `name` | `str` | The network name |
| `stations` | `dict` | Stations in the network |

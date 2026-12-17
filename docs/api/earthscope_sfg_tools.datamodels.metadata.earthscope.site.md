# site

`earthscope_sfg_tools.datamodels.metadata.earthscope.site`

Site metadata model: top-level container for benchmarks, campaigns, and references.

## class `ReferenceFrame`

Geodetic reference frame used at a site over a time interval.

**Fields**

| Name | Type | Description |
|---|---|---|
| `name` | `str` | The name of the reference frame |
| `start` | `Union` | The start date of the reference frame used for the site |
| `end` | `Union` | The end date of the reference frame used for the site |

## class `Site`

GNSS-A site: container for benchmarks, campaigns, and reference frames.

**Fields**

| Name | Type | Description |
|---|---|---|
| `names` | `list` | The names of the site, including the 4 character ID |
| `networks` | `list` | A list networks the site is part of |
| `timeOrigin` | `datetime` | The time origin of the site |
| `localGeoidHeight` | `Union` | The local geoid height of the site |
| `arrayCenter` | `Union` | The array center of the site |
| `campaigns` | `list` | The campaigns associated with the site |
| `benchmarks` | `list` | The benchmarks associated with the site |
| `referenceFrames` | `list` | The reference frames used for the site |

**Methods**

### `Site.export_site(self, filepath: str)`

Write this site to ``filepath`` as indented JSON.

### `Site.print_json(self)`

Pretty-print this site as indented JSON to stdout.

### `Site.return_tats_for_campaign(self, campaign_name: str) -> list[dict[str, Any]] | None`

Return all TATs for a given campaign

Args:
    campaign_name (str): The name of the campaign
Returns:
    List[Dict[str, Any]]: A list of dictionaries containing Benchmark name, Transponder address, and TAT

### `Site.run_component(self, component_type: earthscope_sfg_tools.datamodels.metadata.earthscope.site.TopLevelSiteGroups, component_metadata: dict, add_new: bool = False, update: bool = False, delete: bool = False)`

Generic add, update or delete equipment for the site

### `Site.run_sub_component(self, component_type: earthscope_sfg_tools.datamodels.metadata.earthscope.site.TopLevelSiteGroups, component_name: str, sub_component_type: earthscope_sfg_tools.datamodels.metadata.earthscope.site.SubLevelSiteGroups, sub_component_metadata: dict, add_new: bool = False, update: bool = False, delete: bool = False)`

Generic add, update or delete sub-components (e.g Transponder attached to Benchmark, Survey to campaign)
for the site.

### `Site.validate_components(self)`

If there are no benchmarks, transponders, campaigns, or surveys, print a warning.


## class `SubLevelSiteGroups`

Nested collection names within ``Site`` children (campaigns/benchmarks).

## class `TopLevelSiteGroups`

Top-level collection names within a ``Site`` (used for generic CRUD).

## `import_site(filepath: str)`

Import site data from a JSON file.

"""Top-level metadata catalogs aggregating sites, networks, and stations."""

import json
from pathlib import Path

from pydantic import BaseModel, Field

from .site import Site
from .vessel import Vessel


class NetworkData(BaseModel):
    """A named network of station sites."""

    name: str = Field(..., description="The network name")
    stations: dict[str, Site] = Field(
        default={}, description="Stations in the network"
    )


class MetaDataCatalog(BaseModel):
    """Top-level metadata catalog of all networks and their station sites."""

    name: str | None = Field(default="", description="The catalog name")
    networks: dict[str, NetworkData] = Field(default={}, description="Network catalog")
    info: str | None = Field(default="", description="Optional catalog meta")

    @classmethod
    def load_metadata(cls, data_path: Path, name=None, info=None) -> "MetaDataCatalog":
        """Load a metadata catalog from a path.

        Parameters
        ----------
        data_path : Path
            The path to the data directory.
        name : str, optional
            The name of the catalog, by default None.
        info : str, optional
            Information about the catalog, by default None.

        Returns
        -------
        MetaDataCatalog
            The loaded metadata catalog.
        """
        # load vessels
        vessels = {}
        for vessel in (data_path / "vessels").iterdir():
            if not vessel.is_file() or not vessel.name.endswith(".json"):
                continue
            # Load the vessel JSON file
            vessels[vessel.stem] = Vessel.from_json(vessel)

        network_data = {}
        # load network data
        for network in (data_path / "networks").iterdir():
            # Skip if not a directory (ignores system files like .DS_Store)
            if not network.is_dir():
                continue
            stations = {}

            for station in network.iterdir():
                # Skip directories and non-json files
                if not station.is_file() or not station.name.endswith(".json"):
                    continue

                # Load the site JSON file
                built_site = Site.from_json(station)

                for campaign in built_site.campaigns:
                    try:
                        # Load the vessel json
                        campaign.vessel = vessels[campaign.vesselCode]
                    except KeyError:
                        print(
                            f"Unable to load vessel metadata for {station.name} {campaign.name}"
                        )
                        campaign.vessel = None

                stations[station.stem] = built_site

            network_data[network.stem] = NetworkData(
                name=network.stem, stations=stations
            )
        return cls(name=name, info=info, networks=network_data)

    def show(self):
        """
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
        """
        to_show = {}
        for network_name, network in self.networks.items():
            if not hasattr(to_show, network_name):
                to_show[network_name] = {}
            for station_name, station in network.stations.items():
                if isinstance(station, Site):
                    if not hasattr(to_show[network_name], station_name):
                        to_show[network_name][station_name] = {}
                    for campaign in station.campaigns:
                        campaign_info = {
                            "name": campaign.name,
                            "start": campaign.start.isoformat(),
                            "end": campaign.end.isoformat(),
                        }
                    surveys_info = []
                    for survey in campaign.surveys:
                        surveys_info.append(
                            {
                                "survey_id": survey.id,
                                "start": survey.start.isoformat(),
                                "end": survey.end.isoformat(),
                            }
                        )
                    campaign_info["surveys"] = surveys_info
                    to_show[network_name][station_name] = campaign_info

        print(json.dumps(to_show, indent=2))

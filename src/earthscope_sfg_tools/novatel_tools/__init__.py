"""NovAtel receiver tooling: RANGEA parsing and RINEX header metadata.

RINEX conversion of NovAtel files is ``earthscope_sfg_tools.sfg.Sfg.rinex_export``.
"""

from .novatel_ascii_operations import qcpin_to_novatelpin
from .rangea_parser import (
    GNSSEpoch,
    GNSSSystem,
    Observation,
    Satellite,
    deserialize_rangea,
    epoch_to_dict,
    extract_rangea_from_qcpin,
)
from .utils import MetadataModel

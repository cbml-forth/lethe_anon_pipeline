import subprocess
import xml.etree.ElementTree as etree
from collections import namedtuple
from hashlib import sha256
from pathlib import Path

from loguru import logger

from lethe.pseudo import PseudonymGenerator

from .defaults import DEFAULT_UIDROOT

CTPResults = namedtuple("CTPResults", ["elapsed_time", "processed_count"])


def _process_ctp_output(lines: list[str]) -> CTPResults:
    elapsed_time = 0
    processed_count = 0
    for line in lines:
        if line.startswith("Elapsed time:"):
            elapsed_time = float(line.strip().split(":")[1].strip())
        elif "Anonymized file" in line:
            processed_count += 1
    return CTPResults(elapsed_time, processed_count)


def run_ctp(
    *,
    input_dir: Path,
    output_dir: Path,
    anon_script: Path,
    site_id: str,
    pepper: str,
    threads: int,
    pseudonym_generator: PseudonymGenerator | None = None,
) -> None:
    # use the folder of the anon.script as the current working directory
    cwd = anon_script.parent

    # To make more difficult the identification of the original provider given
    # the contents of the anonymized DICOM files, we hash the "site id" and add
    # its hex digest as the "provider id" in the result DICOM images. We are using
    # SHA-256 which produces hex string of 32 x 2 = 64 bytes, so it's ok to add it
    # on any tag of "LO" (Long String) value representation (VR) that is at most 64
    # characters/bytes according to DICOM :
    # https://dicom.nema.org/dicom/2013/output/chtml/part05/sect_6.2.html#:~:text=LO
    #
    #
    providerId = sha256(site_id.encode()).hexdigest()

    cmd = [
        "java",
        "-jar",
        "DAT.jar",
        "-n",
        str(threads),
        "-pUIDROOT",
        DEFAULT_UIDROOT,
        "-pPROVIDERID",
        providerId,
        "-pSECRET_KEY",
        pepper,
        "-in",
        str(input_dir.absolute()),
        "-out",
        str(output_dir.absolute()),
    ]
    if pseudonym_generator is not None:  # YOLO, pseudonymize!!
        # Create the Lookup Table (lut) to be given to CTP:
        ctp_lut = output_dir / "__patient_id_lookup_table.txt"
        with open(ctp_lut, "w") as fp:
            ctp_type: str = "ptid"
            fp.writelines(
                f"{ctp_type}/{k} = {v}\n"
                for k, v in pseudonym_generator.to_dict().items()
            )
        cmd.extend(["-lut", str(ctp_lut)])

        # Make sure that the CTP script has the @lookup command for PatientID:
        tree = etree.parse(anon_script)
        patient_id_element = tree.find('e[@t="00100020"]')
        patient_name_element = tree.find('e[@t="00100010"]')
        if patient_id_element is not None:
            # Updating CTP script to use @lookup for PatientID:
            patient_id_element.text = "@lookup(this,ptid)"
        if patient_name_element is not None:
            # and also for PatientName. The lookup table is keyed by PatientID,
            # so look up the PatientID: "this" would be the patient's name,
            # which is never in the table, and CTP quarantines every file.
            patient_name_element.text = "@lookup(PatientID,ptid)@param(^Anonymous)"
        anon_script = output_dir / "__anon.script"
        tree.write(
            anon_script,
            xml_declaration=False,
            encoding="UTF-8",
            short_empty_elements=False,
        )

    cmd.extend(["-da", str(anon_script)])

    logger.info(f"Running CTP command, output will be saved to {output_dir}")
    # logger.info(" ".join(cmd))
    process = subprocess.Popen(
        cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, cwd=cwd
    )
    output, err = process.communicate()
    results = _process_ctp_output(output.decode("utf-8").splitlines())
    for line in err.decode("utf-8").splitlines():
        print(f"CTP ERROR: {line}")
    logger.info(
        f"CTP command completed, elapsed time: {results.elapsed_time} seconds, files anonymized: {results.processed_count}"
    )

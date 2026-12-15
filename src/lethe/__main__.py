import os
import sys
import tempfile
import textwrap
from itertools import groupby
from operator import attrgetter
from pathlib import Path
from typing import Annotated

import rich
import typer
import uuid7
from loguru import logger
from rich.console import Console
from rich.table import Table
from stdnum import luhn

from .dcm_deidentify import run_ctp
from .defaults import (
    DEFAULT_CPU_THREADS,
    DEFAULT_IGNORE_CSV_PREFIX,
    DEFAULT_PATIENT_ID_PREFIX,
    DEFAULT_STATE_DIR,
    DEFAULT_STUDIES_METADATA_CSV,
    DEFAULT_UIDROOT,
)
from .dicom_utils import series_information, studies_information, unique_patient_ids
from .hash_clinical import hash_clinical_csvs
from .ocr_deidentify import perform_ocr
from .output_dir import copy_and_organize, native_rmtrees
from .pseudo import PseudonymGenerator
from .version import __version__

INPUT_DIR: Path = Path("/input")
OUTPUT_DIR: Path = Path("/output")


cli = typer.Typer(add_completion=False)
utils_cli = typer.Typer()
cli.add_typer(utils_cli, name="utils", help="Additional utilities")


def _configure_logging(level: str = "INFO") -> None:
    """Send log messages of `level` and above to stderr, in our own format"""
    logger.remove()
    logger.add(
        sink=sys.stderr,
        level=level,
        format="<green>{time:YYYY-MM-DD HH:mm:ss.SSS}</green> "
        "| <level>{level: <8}</level> | "
        "{function}:{line} - <level>{message}</level>",
    )


_configure_logging()


def _create_secret_key() -> str:
    u = uuid7.create().hex
    d = luhn.calc_check_digit(u, alphabet="0123456789abcdef")
    return f"{u}{d}"


def _valid_secret_key(secret_key: str) -> bool:
    if len(secret_key) != 33:
        return False
    return luhn.is_valid(secret_key, alphabet="0123456789abcdef")


def _make_pseudonym_generator(
    state_dir: str,
    site_id: str,
    pseudonym_prefix: str,
) -> PseudonymGenerator:
    return PseudonymGenerator(
        f"{state_dir}/{site_id}",
        pseudonym_prefix.format(site_id=site_id),
    )


def _header_info() -> str:
    return textwrap.dedent(
        f"""
    ██╗     ███████╗████████╗██╗  ██╗███████╗
    ██║     ██╔════╝╚══██╔══╝██║  ██║██╔════╝
    ██║     █████╗     ██║   ███████║█████╗
    ██║     ██╔══╝     ██║   ██╔══██║██╔══╝
    ███████╗███████╗   ██║   ██║  ██║███████╗
    ╚══════╝╚══════╝   ╚═╝   ╚═╝  ╚═╝╚══════╝
    Version: {__version__}
    "Lethe" DICOM Anonymization Tool, by CBML, FORTH-ICS
    Licensed under the EUPL v1.2
    Provided "as is" without warranty. Use at your own risk.

    """,
    )


def version_callback(value: bool):
    console = Console()
    if value:
        console.print(_header_info(), justify="left")
        console.print("Default settings", style="bold underline", justify="left")
        console.print(f"UID root: {DEFAULT_UIDROOT}")
        console.print(f"Patient ID prefix: {DEFAULT_PATIENT_ID_PREFIX}")
        console.print(f"Studies metadata CSV: {DEFAULT_STUDIES_METADATA_CSV}")
        console.print(f"Ignore CSV prefix: {DEFAULT_IGNORE_CSV_PREFIX}")
        console.print(f"State directory: {DEFAULT_STATE_DIR}")
        console.print(f"CPU threads: {DEFAULT_CPU_THREADS}")
        raise typer.Exit()


@utils_cli.command(help="Create a new 'secret' key to use for anonymization")
def secret():
    secret = _create_secret_key()
    console = Console()
    console.print(f"[bold][magenta]{secret}[/]")


@utils_cli.command(
    help="Extract and print the unique Series descriptions from input DICOM files"
)
def series_info(
    input_dir: Annotated[
        Path,
        typer.Argument(
            help="Input directory to read DICOM files from", show_default=True
        ),
    ] = INPUT_DIR,
    grouped: Annotated[
        bool,
        typer.Option("--grouped/--ungrouped", help="Group series by description"),
    ] = True,
    csv: Annotated[
        bool,
        typer.Option("--csv", help="Print series information in CSV format"),
    ] = False,
):
    series_info_list = series_information(input_dir)
    # UnGrouped but sorted by PatientID:
    if not grouped:
        if csv:
            import clevercsv

            writer = clevercsv.writer(sys.stdout, "excel")

            writer.writerow(
                [
                    "PatientID",
                    "StudyUID",
                    "SeriesUID",
                    "Modality",
                    "SeriesDescription",
                    "ImageCount",
                ]
            )

            for info in series_info_list:
                writer.writerow(
                    [
                        info.patient_id,
                        info.study_uid,
                        info.series_uid,
                        info.modality,
                        info.series_description,
                        f"{info.image_count}",
                    ]
                )
            return

        console = Console()

        table = Table(title="Series information")
        table.add_column("PatientID")
        table.add_column("StudyUID")
        table.add_column("SeriesUID")
        table.add_column("Modality")
        table.add_column("SeriesDescription")
        table.add_column("ImageCount")

        for info in series_info_list:
            table.add_row(
                info.patient_id,
                info.study_uid,
                info.series_uid,
                info.modality,
                info.series_description,
                f"{info.image_count}",
            )
        console.print()
        console.print(table)
        return
    # Grouped by SeriesDescription:
    key: attrgetter[str] = attrgetter("series_description")
    series_info = sorted(series_info_list, key=key)

    rows: list[tuple[str, str, str, str, str]] = []
    total_count = 0
    total_img_count = 0
    for descr, g in groupby(series_info, key):
        infos = list(g)
        total_count += len(infos)
        total_img_count += sum(i.image_count for i in infos)
        modalities = {i.modality for i in infos}
        pids_cnt = len({i.patient_id for i in infos})
        studies_cnt = len({(i.patient_id, i.study_uid) for i in infos})
        rows.append(
            (
                descr,
                ",".join(modalities),
                f"{pids_cnt}",
                f"{studies_cnt}",
                f"{len(infos)}",
            )
        )

    if csv:
        import clevercsv

        writer = clevercsv.writer(sys.stdout, "excel")

        writer.writerow(
            [
                "series_description",
                "modalities",
                "patients_count",
                "studies_count",
                "series_count",
            ]
        )

        for row in rows:
            writer.writerow(row)
        return

    console = Console()

    table = Table(title="Series information (Series are grouped by their descriptions)")

    table.add_column("Series Description", justify="left", style="bold", no_wrap=True)
    table.add_column("Modalities", style="magenta")
    table.add_column("Patients count")
    table.add_column("Studies count")
    table.add_column("Series count", style="green")

    pids = {i.patient_id for i in series_info}
    studies = {(i.patient_id, i.study_uid) for i in series_info}
    for row in rows:
        table.add_row(*row)
    console.print()
    console.print(table)
    console.print(f"Total count of unique Patients: {len(pids)}", style="bold")
    console.print(f"Total count of unique Studies: {len(studies)}", style="bold")
    console.print(f"Total count of unique Series: {total_count}", style="bold")
    console.print(f"Total count of DICOM files: {total_img_count}", style="bold")


@utils_cli.command(
    help="Extract and print the unique Study descriptions from input DICOM files"
)
def study_info(
    input_dir: Annotated[
        Path,
        typer.Argument(
            help="Input directory to read DICOM files from", show_default=True
        ),
    ] = INPUT_DIR,
    csv: Annotated[
        bool,
        typer.Option("--csv", help="Print series information in CSV format"),
    ] = False,
):
    series_info_list = studies_information(input_dir)
    # UnGrouped but sorted by PatientID:
    if csv:
        import clevercsv

        writer = clevercsv.writer(sys.stdout, "excel")

        writer.writerow(
            [
                "PatientID",
                "StudyUID",
                "StudyDate",
                "StudyDescription",
                "Episode",
                "ImagingTimepoint",
            ]
        )

        for info in series_info_list:
            writer.writerow(
                [
                    info.patient_id,
                    info.study_uid,
                    info.study_date,
                    info.study_description,
                    "",
                    "",
                ]
            )
        return

    console = Console()

    table = Table(title="Study information")
    table.add_column("PatientID")
    table.add_column("StudyUID")
    table.add_column("StudyDate")
    table.add_column("StudyDescription")

    for info in series_info_list:
        table.add_row(
            info.patient_id,
            info.study_uid,
            info.study_date,
            info.study_description,
        )
    console.print()
    console.print(table)


@utils_cli.command(
    help="Export the mappings from source patient ids to the pseudonymized ones"
)
def export_lookup(
    site_id: Annotated[
        str,
        typer.Argument(
            help="The SITE-ID provided by the EUCAIM Technical team",
        ),
    ],
    pseudonym_prefix: Annotated[
        str,
        typer.Option(
            help="The prefix to use for the patient's pseudonym id. You can use it as a template, passing '{site_id}' somewhere in it",
            show_default=True,
        ),
    ] = "{site_id}_",
    state_dir: Annotated[
        str,
        typer.Option(
            help="The directory to use for storing state like lookup tables",
            show_default=True,
        ),
    ] = str(DEFAULT_STATE_DIR),
    csv: Annotated[
        bool,
        typer.Option("--csv", help="Export mappings in CSV format"),
    ] = False,
    tsv: Annotated[
        bool,
        typer.Option("--tsv", help="Export mappings in TSV format"),
    ] = False,
):
    pseudonym_gen = _make_pseudonym_generator(
        state_dir=state_dir,
        site_id=site_id,
        pseudonym_prefix=pseudonym_prefix,
    )

    if csv:
        pseudonym_gen.export_pseudonyms(dialect="excel")
        return
    if tsv:
        pseudonym_gen.export_pseudonyms(dialect="excel-tab")
        return

    console = Console()

    table = Table(title="Patient ID Lookup Table")
    table.add_column("Source PatientID")
    table.add_column("Pseudonym")

    for source_id, pseudonym in pseudonym_gen.items():
        table.add_row(source_id, pseudonym)
    console.print()
    console.print(table)


@cli.command(help="Run the DICOM anonymization pipeline")
def run(
    ctx: typer.Context,
    site_id: Annotated[
        str,
        typer.Argument(
            help="The SITE-ID provided by the EUCAIM Technical team",
        ),
    ],
    input_dir: Annotated[
        Path,
        typer.Argument(
            help="Input directory to read DICOM files from", show_default=True
        ),
    ] = INPUT_DIR,
    output_dir: Annotated[
        Path,
        typer.Argument(
            help="Output directory to write processed DICOM files to",
            show_default=True,
        ),
    ] = OUTPUT_DIR,
    modality: Annotated[
        str,
        typer.Option(
            "--modality",
            help="Image modality: xray or ultrasound",
            show_default=True,
        ),
    ] = "xray",
    dcm_deidentify: Annotated[
        bool,
        typer.Option(
            "--ctp/--no-ctp",
            help=(
                "Perform deidentification in the DICOM metadata in image files. "
                "Uses the RSNA CTP anonymizer and the custom script"
            ),
        ),
    ] = True,
    pseudonymize: Annotated[
        bool,
        typer.Option(
            "--pseudonymize",
            help=(
                "Perform pseudonymization by keeping a lookup table for patient ids in the `state-dir` folder."
                "The generated pseudonyms will be of the form `{pseudonym_prefix}{number}`, "
                "where the number is generated sequentially starting from 1 but reusing existing mappings."
            ),
        ),
    ] = False,
    ocr: Annotated[
        bool,
        typer.Option("--ocr", help="Perform OCR (using Tesseract OCR)"),
    ] = False,
    paddle_ocr: Annotated[
        bool,
        typer.Option(
            "--paddle-ocr",
            help="Perform OCR using PaddleOCR",
        ),
    ] = False,
    threads: Annotated[
        int,
        typer.Option(
            help="Number of threads that RSNA CTP and PaddleOCR (if enabled) will use",
            show_default=True,
        ),
    ] = DEFAULT_CPU_THREADS,
    pepper: Annotated[
        str | None,
        typer.Option(
            "--secret",
            help=(
                "Use the supplied key as the secret key for the anonymization."
                " This also enables 'pseudonymization', but in a diferrent way than the --pseudonymize flag:"
                " the secret key given here will be used for hashing patient ids, so the generated pseudonyms"
                " will be different than the ones generated with `--pseudonymize`."
            ),
        ),
    ] = None,
    hierarchical: Annotated[
        bool,
        typer.Option(
            "--hierarchical/--no-hierarchical",
            help=(
                "Output files will be organized into a hierarchical "
                "Patient / Study / Series folder structure using the anonymized UIDs "
                "as the folder names"
            ),
        ),
    ] = True,
    extract_tags: Annotated[
        bool,
        typer.Option(
            "--tags-extract/--no-tags-extract",
            help=(
                "Extract tags from DICOM files and save them to a CSV file (dcm_series_metadata.csv)"
            ),
        ),
    ] = True,
    verbose_level: Annotated[
        int,
        typer.Option(
            "--verbose",
            "-v",
            count=True,
            metavar="",
            show_default=False,
            help=(
                "Enable verbose logging: -v adds lethe's debug messages, "
                "-vv also the output of CTP and the OCR engine"
            ),
        ),
    ] = 0,
    version: Annotated[
        bool | None,
        typer.Option(
            "--version",
            "-V",
            callback=version_callback,
            is_eager=True,
            help="Print version information",
        ),
    ] = None,
    pseudonym_prefix: Annotated[
        str,
        typer.Option(
            help="The prefix to use for the patient's pseudonym id. You can use it as a template, passing '{site_id}' somewhere in it",
            show_default=True,
        ),
    ] = "{site_id}_",
    state_dir: Annotated[
        str,
        typer.Option(
            help="The directory to use for storing state like lookup tables",
            show_default=True,
        ),
    ] = str(DEFAULT_STATE_DIR),
):
    if paddle_ocr and ocr:
        rich.print(
            "[red][bold]Error:[/bold] Cannot use both PaddleOCR and TesseractOCR: please choose one, use --help for usage information[/red]"
        )
        sys.exit(1)

    if not pepper:
        pepper = _create_secret_key()  # Create a time based (UUIDv7) string as secret
    elif not _valid_secret_key(pepper):
        rich.print("[red][bold]Error:[/bold] Invalid secret key[/red]")
        sys.exit(1)

    rich.print(_header_info())

    # Input/Output directories absolute paths:
    input_dir_images = input_dir.absolute()
    output_dir = output_dir.absolute()

    # 0: info and above; 1 (-v): also lethe's debug messages; 2 (-vv): also
    # the output of the external tools (CTP, OCR engine) and the secret key
    _configure_logging("DEBUG" if verbose_level >= 1 else "INFO")
    more_verbose = verbose_level >= 2

    pseudonym_gen: PseudonymGenerator | None = None
    if pseudonymize:
        pepper = site_id  # We overwrite the "secret" key to be the Site ID since we are pseudonymizing
        pseudonym_gen = _make_pseudonym_generator(
            state_dir=state_dir,
            site_id=site_id,
            pseudonym_prefix=pseudonym_prefix,
        )
        patient_ids = unique_patient_ids(input_dir_images)
        for patient_id in patient_ids:
            pseudonym_gen.assign(patient_id)

    if more_verbose:
        logger.debug(f"Using 'secret' key: {pepper}")

    temp_dirs: list[Path] = []

    try:
        # Step 1: Run OCR if enabled
        if ocr or paddle_ocr:
            ocr_output_dir = Path(tempfile.mkdtemp(dir=output_dir))
            temp_dirs.append(ocr_output_dir)
            perform_ocr(
                input_dir_images,
                ocr_output_dir,
                paddle_ocr=paddle_ocr,
                progress=verbose_level == 0,
                verbose=more_verbose,
                threads=threads,
            )
            input_dir_images = ocr_output_dir

        # Step 2: Run RSNA CTP
        if dcm_deidentify:
            anon_script = Path(os.getcwd()) / "ctp" / "anon.script"
            if hierarchical:
                ctp_output_dir = Path(tempfile.mkdtemp(dir=output_dir))
                temp_dirs.append(ctp_output_dir)
            else:
                ctp_output_dir = output_dir

            run_ctp(
                input_dir=input_dir_images,
                output_dir=ctp_output_dir,
                anon_script=anon_script,
                site_id=site_id,
                pepper=pepper,
                threads=threads,
                pseudonym_generator=pseudonym_gen,
                verbose=more_verbose,
            )
            input_dir_images = ctp_output_dir

        # Step 3: Copy and organize files if hierarchical if needed
        if input_dir_images != output_dir:
            copy_and_organize(
                input_dir_images,
                output_dir,
                restructure=hierarchical,
                extract_tags=extract_tags,
            )

        # Step 4: Hash any clinical CSVs found in the input directory:
        hash_clinical_csvs(
            input_dir,
            output_dir,
            secret_key=pepper,
            pseudonym_generator=pseudonym_gen,
        )
    finally:
        # Clean up: remove any temporary folders
        native_rmtrees(temp_dirs)


if __name__ == "__main__":
    cli(prog_name="")

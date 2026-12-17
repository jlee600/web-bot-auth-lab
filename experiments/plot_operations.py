"""Render the autoscaling and quota figures from the checked-in measurements."""

import argparse
import csv
from math import ceil
from pathlib import Path
from statistics import median

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.ticker import MultipleLocator, PercentFormatter


INK = "#142638"
MUTED = "#486078"
GRID = "#dde5ed"
BLUE = "#235f9e"
TEAL = "#0d756f"
OCHRE = "#9a5219"


def read_csv(directory, filename):
    with (directory / filename).open(newline="") as stream:
        return list(csv.DictReader(stream))


def format_axis(axis):
    axis.set_axisbelow(True)
    axis.grid(axis="y", color=GRID, linewidth=.8)
    axis.spines[["top", "right", "left"]].set_visible(False)
    axis.spines["bottom"].set_color(GRID)
    axis.tick_params(length=0, pad=7, colors=MUTED, labelsize=10)


def header(figure, title, subtitle):
    figure.text(.12, .95, title, fontsize=18, weight="bold", color=INK, va="top")
    figure.text(.12, .887, subtitle, fontsize=10.5, color=MUTED, va="top")


def autoscaling(directory, destination):
    rows = read_csv(directory, "kind-hpa.csv")
    traffic = read_csv(directory, "kind-hpa-traffic.csv")[0]
    ready = [(int(row["elapsed_seconds"]), int(row["ready"])) for row in rows if row["ready"]]
    cpu = [(int(row["elapsed_seconds"]), int(row["cpu_utilization"])) for row in rows if row["cpu_utilization"]]
    peak = max(count for _, count in ready)
    first_peak = next(second for second, count in ready if count == peak)

    figure, (pods, utilization) = plt.subplots(2, 1, figsize=(8.4, 5.5), sharex=True)
    figure.subplots_adjust(left=.12, right=.95, top=.79, bottom=.13, hspace=.54)
    header(figure, "Gateway autoscaling on kind",
           f'{int(traffic["offered_rps"]):,} offered requests/sec · {traffic["duration_seconds"]} seconds · anonymous GET')

    for axis in (pods, utilization):
        format_axis(axis)
        axis.axvline(first_peak, color=MUTED, linewidth=1, linestyle=":", zorder=1)
    pods.step(*zip(*ready), where="post", color=BLUE, linewidth=2.3)
    pods.scatter(*zip(*ready), color=BLUE, s=15, zorder=3)
    pods.set_title("Ready gateway replicas", loc="left", color=INK, fontsize=11.5, weight="bold", pad=7)
    pods.set_ylim(0, peak + 1.1)
    pods.yaxis.set_major_locator(MultipleLocator(2))
    pods.annotate(f"{peak} ready at {first_peak}s", xy=(first_peak, peak),
                  xytext=(9, -13), textcoords="offset points", color=BLUE, weight="bold", va="top")

    utilization.plot(*zip(*cpu), color=TEAL, linewidth=1.8, marker="o", markersize=3.2)
    utilization.axhline(60, color=MUTED, linewidth=1.1, linestyle="--")
    utilization.text(2, 70, "60% HPA target", color=MUTED, fontsize=9)
    utilization.set_title("Average CPU utilization relative to requested CPU", loc="left",
                          color=INK, fontsize=11.5, weight="bold", pad=7)
    highest_cpu = max(value for _, value in cpu)
    utilization.set_ylim(-5, max(100, 100 * ceil(highest_cpu / 100)) + 35)
    utilization.yaxis.set_major_locator(MultipleLocator(100))
    utilization.yaxis.set_major_formatter(PercentFormatter(xmax=100, decimals=0))
    utilization.xaxis.set_major_locator(MultipleLocator(15))
    utilization.set_xlim(-2, max(second for second, _ in ready) + 2)
    utilization.set_xlabel("Seconds since the experiment started", color=MUTED, labelpad=10)
    figure.savefig(destination / "kind-autoscaling.png", dpi=170)
    plt.close(figure)


def limiter_bursts(directory, destination):
    rows = read_csv(directory, "limiter-comparison.csv")
    phases = ("cold", "half-window", "refilled")
    labels = ("Cold burst", "Halfway through window", "After refill")
    algorithms = (("fixed-window", "Fixed Window", BLUE),
                  ("token-bucket", "Token Bucket", TEAL),
                  ("gcra", "GCRA", OCHRE))

    figure, axis = plt.subplots(figsize=(8.4, 4.15))
    figure.subplots_adjust(left=.12, right=.95, top=.70, bottom=.15)
    header(figure, "Requests admitted by each limiter",
           f'{rows[0]["attempts"]} signed requests per burst across two replicas · median of two rounds')

    for i, (key, label, color) in enumerate(algorithms):
        values = [median(int(row["allowed"]) for row in rows
                         if row["algorithm"] == key and row["phase"] == phase) for phase in phases]
        positions = [j + .24 * (i - 1) for j in range(len(phases))]
        bars = axis.bar(positions, values, width=.19, color=color, label=label, zorder=3)
        axis.bar_label(bars, labels=[f"{value:g}" for value in values], padding=3,
                       color=color, fontsize=10, weight="bold")

    format_axis(axis)
    axis.legend(loc="lower left", bbox_to_anchor=(-.012, 1.06), ncols=3,
                frameon=False, labelcolor=MUTED, fontsize=9.5, handlelength=1.2)
    axis.set_xticks(range(len(phases)), labels)
    axis.set_ylabel("Requests admitted", color=MUTED, labelpad=10)
    axis.set_ylim(0, 48)
    axis.set_yticks([0, 10, 20, 30, 40])
    figure.savefig(destination / "limiter-bursts.png", dpi=170)
    plt.close(figure)


def main():
    default = Path(__file__).resolve().parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input-dir", type=Path, default=default)
    parser.add_argument("--output-dir", type=Path, default=default)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    with plt.rc_context({"font.size": 10, "font.family": "DejaVu Sans", "figure.facecolor": "white"}):
        autoscaling(args.input_dir, args.output_dir)
        limiter_bursts(args.input_dir, args.output_dir)


if __name__ == "__main__":
    main()

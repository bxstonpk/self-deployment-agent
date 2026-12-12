import { useEffect, useRef } from "react";
import * as echarts from "echarts/core";
import { BarChart, HeatmapChart, LineChart, SankeyChart, ScatterChart } from "echarts/charts";
import {
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  VisualMapComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";

// Only what the Analytics page draws, so the bundle carries no more of
// ECharts than that. The page itself is loaded lazily (App.tsx), so none of
// this reaches anyone who never opens it.
echarts.use([
  BarChart, HeatmapChart, LineChart, SankeyChart, ScatterChart,
  DataZoomComponent, GridComponent, LegendComponent, TooltipComponent, VisualMapComponent,
  CanvasRenderer,
]);

export type EChartOption = echarts.EChartsCoreOption;

// One chart: created once, given each new option whole (notMerge, so a
// series that went away goes away), resized with its box, and disposed
// with the component. `label` is what a screen reader hears for the
// canvas; every chart on the page also has its numbers in a table.
export function EChart({
  option,
  height = 280,
  label,
  dimmed = false,
}: {
  option: EChartOption;
  height?: number;
  label: string;
  dimmed?: boolean;
}) {
  const box = useRef<HTMLDivElement>(null);
  const chart = useRef<echarts.ECharts | null>(null);

  useEffect(() => {
    if (!box.current) return;
    const c = echarts.init(box.current, undefined, { renderer: "canvas" });
    chart.current = c;
    const ro = new ResizeObserver(() => c.resize());
    ro.observe(box.current);
    return () => {
      ro.disconnect();
      c.dispose();
      chart.current = null;
    };
  }, []);

  useEffect(() => {
    chart.current?.setOption(option, { notMerge: true });
  }, [option]);

  return (
    <div
      ref={box}
      className={`echart${dimmed ? " echart-dimmed" : ""}`}
      style={{ height }}
      role="img"
      aria-label={label}
    />
  );
}

import { init, use, type EChartsType } from "echarts/core";
import { LineChart, PieChart, ScatterChart } from "echarts/charts";
import {
  AxisPointerComponent,
  GridComponent,
  TooltipComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";

use([
  LineChart,
  PieChart,
  ScatterChart,
  AxisPointerComponent,
  GridComponent,
  TooltipComponent,
  CanvasRenderer,
]);

export { init, type EChartsType };

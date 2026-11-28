import { AreaChart, type ChartProps } from '@fluentui/react-charts'
import { webDarkTheme, webLightTheme } from '@fluentui/react-components'
import { useMemo } from 'react'
import { catppuccinTraffic } from './catppuccin'
import type { UiText } from './text'
import type { SpeedPoint } from './types'

const MIN_SCALE_SPEED = 100 * 1024
const noTicks: number[] = []
const margins = { top: 2, right: 0, bottom: 2, left: 0 }
const svgProps = { 'aria-hidden': true } as const

export function SpeedChart({ history, dark, catppuccin, labels }: { history: SpeedPoint[]; dark: boolean; catppuccin: boolean; labels: UiText['traffic'] }) {
  const colors = useMemo(() => {
    if (catppuccin) return catppuccinTraffic(dark)
    const fluent = dark ? webDarkTheme : webLightTheme
    return { download: fluent.colorPaletteBlueForeground2, upload: fluent.colorPaletteGreenForeground1 }
  }, [catppuccin, dark])
  const maxSpeed = useMemo(() => Math.max(MIN_SCALE_SPEED, ...history.flatMap((point) => [point.up, point.down])), [history])
  const chartData = useMemo<ChartProps>(() => ({
    lineChartData: [
      {
        legend: labels.download,
        color: colors.download,
        hideNonActiveDots: true,
        lineOptions: { curve: 'linear', strokeWidth: 1.5, strokeLinecap: 'round' },
        data: history.map((point, index) => ({ x: index, y: point.down })),
      },
      {
        legend: labels.upload,
        color: colors.upload,
        hideNonActiveDots: true,
        lineOptions: { curve: 'linear', strokeWidth: 1.5, strokeLinecap: 'round', strokeDasharray: '4 2' },
        data: history.map((point, index) => ({ x: index, y: point.up })),
      },
    ],
  }), [history, labels, colors])

  return (
    <div className="speed-chart" role="img" aria-label={labels.chart}>
      <AreaChart
        data={chartData}
        height={100}
        width={300}
        yMinValue={0}
        yMaxValue={maxSpeed}
        yAxisTickCount={1}
        xAxisTickCount={1}
        tickValues={noTicks}
        yAxisTickValues={noTicks}
        margins={margins}
        mode="tozeroy"
        hideLegend
        hideTooltip
        enableGradient
        enablePerfOptimization
        optimizeLargeData
        svgProps={svgProps}
      />
    </div>
  )
}

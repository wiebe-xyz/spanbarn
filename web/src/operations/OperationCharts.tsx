import type { CSSProperties, ReactElement, ReactNode } from 'react'
import {
  LineChart,
  Line,
  BarChart,
  Bar,
  AreaChart,
  Area,
  XAxis,
  YAxis,
  Tooltip,
  Legend,
  ResponsiveContainer,
  CartesianGrid,
} from 'recharts'
import type { ChartPoint } from './chartData'

const AXIS_TICK = { fontSize: 11, fill: 'var(--text-muted)' }
const CHART_MARGIN = { top: 4, right: 8, bottom: 0, left: -16 }

const TOOLTIP_STYLE: CSSProperties = {
  background: 'var(--surface)',
  border: '1px solid var(--border)',
  borderRadius: 8,
  color: 'var(--text)',
}

function ChartCard({ title, children, style }: { title: string; children: ReactNode; style?: CSSProperties }): ReactElement {
  return (
    <div className="card" style={style}>
      <div style={{ fontSize: '0.875rem', fontWeight: 600, marginBottom: '0.75rem' }}>{title}</div>
      {children}
    </div>
  )
}

function Axes(): ReactElement {
  return (
    <>
      <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" />
      <XAxis dataKey="time" tick={AXIS_TICK} />
      <YAxis tick={AXIS_TICK} width={40} />
    </>
  )
}

function LatencyChart({ data, compare }: { data: ChartPoint[]; compare: boolean }): ReactElement {
  return (
    <ChartCard title="Latency (ms)">
      <ResponsiveContainer width="100%" height={200}>
        <LineChart data={data} margin={CHART_MARGIN}>
          <Axes />
          <Tooltip contentStyle={TOOLTIP_STYLE} formatter={(value) => [`${Number(value).toFixed(2)} ms`]} />
          <Legend verticalAlign="top" align="right" iconType="line" wrapperStyle={{ fontSize: 11, paddingBottom: 4 }} />
          <Line type="monotone" dataKey="p99" name="p99" stroke="#ef4444" dot={false} strokeWidth={2} />
          <Line type="monotone" dataKey="p95" name="p95" stroke="#eab308" dot={false} strokeWidth={2} />
          <Line type="monotone" dataKey="p50" name="p50" stroke="#3b82f6" dot={false} strokeWidth={2} />
          {compare && <Line type="monotone" dataKey="prevP99" name="prev p99" stroke="#ef4444" dot={false} strokeWidth={1.5} strokeDasharray="4 3" />}
          {compare && <Line type="monotone" dataKey="prevP95" name="prev p95" stroke="#eab308" dot={false} strokeWidth={1.5} strokeDasharray="4 3" />}
          {compare && <Line type="monotone" dataKey="prevP50" name="prev p50" stroke="#3b82f6" dot={false} strokeWidth={1.5} strokeDasharray="4 3" />}
        </LineChart>
      </ResponsiveContainer>
    </ChartCard>
  )
}

function ThroughputChart({ data, compare }: { data: ChartPoint[]; compare: boolean }): ReactElement {
  return (
    <ChartCard title="Throughput (requests)">
      <ResponsiveContainer width="100%" height={180}>
        <BarChart data={data} margin={CHART_MARGIN}>
          <Axes />
          <Tooltip contentStyle={TOOLTIP_STYLE} />
          <Bar dataKey="count" fill="#3b82f6" radius={[2, 2, 0, 0]} />
          {compare && <Bar dataKey="prevCount" name="prev count" fill="#3b82f640" radius={[2, 2, 0, 0]} />}
        </BarChart>
      </ResponsiveContainer>
    </ChartCard>
  )
}

function ErrorRateChart({ data, compare }: { data: ChartPoint[]; compare: boolean }): ReactElement {
  return (
    <ChartCard title="Error Rate (%)" style={{ marginBottom: '1.5rem' }}>
      <ResponsiveContainer width="100%" height={150}>
        <AreaChart data={data} margin={CHART_MARGIN}>
          <Axes />
          <Tooltip contentStyle={TOOLTIP_STYLE} />
          <Area type="monotone" dataKey="errorRate" stroke="#ef4444" fill="#ef444440" />
          {compare && <Area type="monotone" dataKey="prevErrorRate" name="prev error rate" stroke="#ef4444" fill="none" strokeDasharray="4 3" />}
        </AreaChart>
      </ResponsiveContainer>
    </ChartCard>
  )
}

// The latency and throughput charts side by side, the error rate chart below.
export function OperationCharts({ data, compare }: { data: ChartPoint[]; compare: boolean }): ReactElement {
  return (
    <>
      <div className="charts-grid" style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '1rem', marginBottom: '1.5rem' }}>
        <LatencyChart data={data} compare={compare} />
        <ThroughputChart data={data} compare={compare} />
      </div>
      <ErrorRateChart data={data} compare={compare} />
    </>
  )
}

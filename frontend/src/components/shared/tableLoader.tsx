import { PageLoader } from './PageLoader'

export const tableLoader = (spinning = false) => ({
  spinning,
  indicator: <span style={{ width: 42, height: 42 }}>
    <PageLoader size="compact" label="Loading rows" />
  </span>,
})

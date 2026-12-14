import './pageLoader.css'

type LoaderSize = 'screen' | 'page' | 'panel' | 'compact'

export function PageLoader({ label = 'Loading', size = 'page' }: { label?: string; size?: LoaderSize }) {
  return (
    <span className={`nv-loader nv-loader--${size}`} role="status" aria-label={label}>
      <span className="nv-orbit" aria-hidden="true">
        <img src="/favicon.svg" alt="" />
      </span>
    </span>
  )
}

// The centred spinner shown while the session or a page's file is loading.
export function PageSpinner() {
  return (
    <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center' }}>
      <span className="spinner" role="status" aria-label="Loading" />
    </div>
  )
}

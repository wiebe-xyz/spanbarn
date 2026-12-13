export type Project = {
  id: number
  slug: string
  name: string
  status: string
  createdAt: string
}

export type ProjectStats = {
  projectId: number
  spanCount: number
  errorCount: number
}

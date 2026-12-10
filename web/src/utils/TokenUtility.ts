// How many projects a token is held to, in words; none held reaches every project.
export const projectsLabel = (count: number) => {
  if (count === 0) return "All projects";
  return count === 1 ? "1 project" : `${count} projects`;
};

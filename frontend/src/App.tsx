import { PCBEditor } from "./ui/PCBEditor";

// TODO: projectId will come from routing once project selection exists.
function App() {
  return <PCBEditor projectId="local-dev" />;
}

export default App;

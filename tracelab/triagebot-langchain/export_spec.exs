# Prints, as JSON, everything the two agents must share: the system prompt exactly as Normandy
# sends it, the model settings, the tool definitions and the incident data.
alias Normandy.Components.SystemPromptGenerator
alias Triagebot.{Agent, Incidents, Script}

agent = Agent.new(client: Script.client!("healthy"))
"unknown service \"\"; known: " <> known = Incidents.unknown("")

services =
  for name <- String.split(known, ", "), into: %{} do
    read = fn kind ->
      {:ok, text} = Incidents.read(kind, name)
      text
    end

    {name,
     %{
       query_metrics: read.(:metrics),
       search_logs: read.(:logs),
       list_deploys: read.(:deploys)
     }}
  end

tools =
  for {_name, entry} <- Enum.sort(agent.toolset.tools) do
    tool = entry.tool
    module = tool.__struct__

    %{
      name: module.name(tool),
      description: module.description(tool),
      # Normandy leaves these keys out of its requests too.
      input_schema: Map.drop(module.input_schema(tool), [:"$schema", :title, :property_order])
    }
  end

%{
  model: agent.model,
  max_tokens: agent.max_tokens,
  system_prompt: SystemPromptGenerator.generate_prompt(agent.prompt_specification),
  tools: tools,
  known: known,
  services: services
}
|> JSON.encode!()
|> IO.puts()

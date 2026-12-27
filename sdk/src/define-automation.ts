import type { Topic, EventPayloads } from "./events.generated.ts";
import type { ConfigSchema, InputValues } from "./config-schema.ts";
import type { Ctx } from "./context.ts";

export type Handler<T extends Topic, S extends ConfigSchema> = (payload: EventPayloads[T], ctx: Ctx<S>) => Promise<boolean>;

// RunHandler handles a run someone starts by hand, with the values the automation's inputs ask them for.
export type RunHandler<S extends ConfigSchema, I extends ConfigSchema> = (values: InputValues<I>, ctx: Ctx<S>) => Promise<boolean>;

export interface DefineAutomationOptions<S extends ConfigSchema, I extends ConfigSchema = ConfigSchema> {
  name: string;
  description: string;
  config?: S;
  // The values a run by hand asks for, in the shape of config; onRun handles it.
  inputs?: I;
}

// Automation is the code-declared surface an automation announces over the
// dial-in connection: name, description, subscriptions, and config
// schema all come from here, never edited by the platform UI.
export class Automation<S extends ConfigSchema = ConfigSchema, I extends ConfigSchema = ConfigSchema> {
  readonly name: string;
  readonly description: string;
  readonly configSchema: S;
  readonly inputs: I;
  private readonly handlers = new Map<Topic, Handler<Topic, S>>();
  private runHandler: RunHandler<S, I> | undefined;

  constructor(opts: DefineAutomationOptions<S, I>) {
    if (!opts.name.trim()) throw new Error("defineAutomation requires a non-empty name");
    this.name = opts.name;
    this.description = opts.description;
    this.configSchema = opts.config ?? ({} as S);
    this.inputs = opts.inputs ?? ({} as I);
  }

  on<T extends Topic>(topic: T, handler: Handler<T, S>): this {
    this.handlers.set(topic, handler as Handler<Topic, S>);
    return this;
  }

  // onRun lets people run the automation by hand, from its page or over MCP; without it there is no Run button.
  onRun(handler: RunHandler<S, I>): this {
    this.runHandler = handler;
    return this;
  }

  getRunHandler(): RunHandler<S, I> | undefined {
    return this.runHandler;
  }

  getHandler(topic: string): Handler<Topic, S> | undefined {
    return this.handlers.get(topic as Topic);
  }

  get subscriptions(): Topic[] {
    return [...this.handlers.keys()];
  }
}

export function defineAutomation<S extends ConfigSchema, I extends ConfigSchema>(opts: DefineAutomationOptions<S, I>): Automation<S, I> {
  return new Automation(opts);
}

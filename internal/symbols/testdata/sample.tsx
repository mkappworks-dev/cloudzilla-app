type Props = { title: string; onOpen: () => void };

export const Panel = ({ title, onOpen }: Props) => {
  const label = title;
  return <Button label={label} onClick={onOpen}>Panel</Button>;
};

function Button(props: { label: string; onClick: () => void }) {
  return <button>{props.label}</button>;
}

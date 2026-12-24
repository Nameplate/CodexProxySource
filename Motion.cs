using System;
using System.ComponentModel;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Shapes;

namespace CodexProxy
{
    // ButtonBase supplies capture, cancel-on-leave and Space handling. A command
    // from the automation peer also goes through the same confirmed-state gate.
    public sealed class ProxyToggle : ToggleButton
    {
        protected override void OnToggle()
        {
            if(IsEnabled) RaiseEvent(new RoutedEventArgs(ClickEvent,this));
        }
        protected override void OnClick() { OnToggle(); }
        protected override void OnKeyDown(KeyEventArgs e)
        {
            if(e.IsRepeat && (e.Key==Key.Space || e.Key==Key.Enter)) {e.Handled=true;return;}
            base.OnKeyDown(e);
        }
    }

    // The 320 ms change of pose and the 360 ms flyby use a single clock.
    // Reading the current transform into 'start' makes reversing continuous.
    internal sealed class Flight : DoubleAnimationBase
    {
        readonly double start,end,offset;
        readonly KeySpline ease=new KeySpline(.22,1,.36,1);

        internal Flight(double start,double end,double offset)
        {
            this.start=start;
            this.end=end;
            this.offset=offset;
            Duration=TimeSpan.FromMilliseconds(offset==0 ? 320 : 360);
        }
        protected override Freezable CreateInstanceCore() {return new Flight(start,end,offset);}
        protected override double GetCurrentValueCore(double origin,double destination,AnimationClock clock)
        {
            double u=clock.CurrentProgress.GetValueOrDefault();
            if(u>=1) return end;
            double phase=offset==0 ? u : Math.Min(1,u*360/320);
            return start+(end-start)*ease.GetSplineProgress(phase)+offset*Math.Sin(Math.PI*u);
        }
    }

    internal sealed class Motion : IDisposable
    {
        readonly Window window;
        readonly ToggleButton toggle;
        readonly CheckBox history;
        readonly Button check;
        readonly RotateTransform tilt,spinner=new RotateTransform();
        readonly TranslateTransform position,slide=new TranslateTransform();
        readonly ScaleTransform stretch=new ScaleTransform(),shrink=new ScaleTransform();
        readonly Path trail,tick;
        readonly SolidColorBrush[] facets=new SolidColorBrush[4];
        readonly SolidColorBrush track=new SolidColorBrush();
        readonly Color[] mint={ColorOf("#C7F2E3"),ColorOf("#279C75"),ColorOf("#57BA94"),ColorOf("#96DEC4")};
        readonly Color[] grey={ColorOf("#E6EBF1"),ColorOf("#90A0AE"),ColorOf("#B0BDCA"),ColorOf("#CAD3DD")};
        readonly DependencyPropertyDescriptor pressed=DependencyPropertyDescriptor.FromProperty(
            ButtonBase.IsPressedProperty,typeof(ButtonBase));
        bool enabled,checking,reduced,disposed;

        static Color ColorOf(string value) {return (Color)ColorConverter.ConvertFromString(value);}
        static TimeSpan Ms(int ms) {return TimeSpan.FromMilliseconds(ms);}
        bool Visible {get{return !disposed && window.IsVisible && window.WindowState!=WindowState.Minimized;}}
        static T Part<T>(Control owner,string name) where T:class
        {
            owner.ApplyTemplate();
            return (T)owner.Template.FindName(name,owner);
        }

        internal Motion(Window window)
        {
            this.window=window;
            reduced=!SystemParameters.ClientAreaAnimation;
            toggle=(ToggleButton)window.FindName("Switch");
            history=(CheckBox)window.FindName("History");
            check=(Button)window.FindName("Check");
            var plane=(Canvas)window.FindName("Plane");
            trail=(Path)window.FindName("Trail");
            var pose=(TransformGroup)plane.RenderTransform;
            tilt=(RotateTransform)pose.Children[0];
            position=(TranslateTransform)pose.Children[1];
            for(int i=0;i<facets.Length;i++)
            {
                var face=(Path)plane.Children[i];
                face.Fill=facets[i]=new SolidColorBrush(grey[i]);
            }

            Part<Border>(toggle,"Track").Background=track;
            var group=new TransformGroup();
            group.Children.Add(stretch);
            group.Children.Add(slide);
            Part<Border>(toggle,"Thumb").RenderTransform=group;
            Part<Border>(check,"Surface").RenderTransform=shrink;
            Part<Path>(check,"Progress").RenderTransform=spinner;
            tick=Part<Path>(history,"Tick");
            pressed.AddValueChanged(toggle,TogglePressed);
            pressed.AddValueChanged(check,CheckPressed);
            history.Checked+=HistoryChanged;
            history.Unchecked+=HistoryChanged;
            window.Tag=Visibility.Collapsed;
            window.PreviewKeyDown+=KeyboardFocus;
            window.PreviewMouseDown+=PointerFocus;
            window.StateChanged+=WindowStateChanged;
            window.IsVisibleChanged+=VisibilityChanged;
            SystemParameters.StaticPropertyChanged+=PreferencesChanged;
            Settle();
        }

        static void Move(IAnimatable owner,DependencyProperty property,double target,int ms)
        {
            var obj=(DependencyObject)owner;
            double current=(double)obj.GetValue(property);
            owner.BeginAnimation(property,null);
            if(ms==0 || target==current) {obj.SetValue(property,target);return;}
            obj.SetValue(property,current);
            var curve=new DoubleAnimationUsingKeyFrames();
            curve.KeyFrames.Add(new DiscreteDoubleKeyFrame(current,KeyTime.FromTimeSpan(TimeSpan.Zero)));
            curve.KeyFrames.Add(new SplineDoubleKeyFrame(target,KeyTime.FromTimeSpan(Ms(ms)),new KeySpline(.22,1,.36,1)));
            owner.BeginAnimation(property,curve);
        }
        static void Tint(SolidColorBrush brush,Color to,int ms)
        {
            Color from=brush.Color;
            brush.BeginAnimation(SolidColorBrush.ColorProperty,null);
            brush.Color=to;
            if(ms>0 && from!=to)
                brush.BeginAnimation(SolidColorBrush.ColorProperty,new ColorAnimation(from,to,Ms(ms)){
                    FillBehavior=FillBehavior.Stop, EasingFunction=new CubicEase {EasingMode=EasingMode.EaseOut} });
        }
        static void Pose(Transform transform,DependencyProperty property,double target,double offset,bool animate)
        {
            double start=(double)transform.GetValue(property);
            transform.BeginAnimation(property,null);
            transform.SetValue(property,animate ? start : target);
            if(animate) transform.BeginAnimation(property,new Flight(start,target,offset));
        }
        internal void SetMode(bool on,bool animate)
        {
            enabled=on;
            animate=animate && Visible;
            bool travel=animate && !reduced;
            int colorMs=animate ? (reduced ? 90 : 320) : 0;
            Move(slide,TranslateTransform.XProperty,on ? 22 : 0,travel ? 210 : 0);
            Tint(track,ColorOf(on ? "#0C8C69" : "#BDC5C7"),Math.Min(colorMs,210));
            Pose(position,TranslateTransform.XProperty,on ? 0 : -4,on ? 3 : 0,travel);
            Pose(position,TranslateTransform.YProperty,on ? 0 : 3,on ? -3 : 0,travel);
            Pose(tilt,RotateTransform.AngleProperty,on ? 0 : 7,on ? -3 : 0,travel);
            for(int i=0;i<facets.Length;i++) Tint(facets[i],on ? mint[i] : grey[i],colorMs);
            Move(trail,UIElement.OpacityProperty,on ? 1 : 0,colorMs);
        }
        void TogglePressed(object sender,EventArgs e)
        {
            stretch.CenterX=enabled ? 22 : 0;
            Move(stretch,ScaleTransform.ScaleXProperty,toggle.IsPressed && !reduced ? 24.0/22 : 1,
                Visible && !reduced ? 80 : 0);
        }
        void CheckPressed(object sender,EventArgs e)
        {
            double target=check.IsPressed && !reduced ? .98 : 1;
            int ms=Visible && !reduced ? 80 : 0;
            Move(shrink,ScaleTransform.ScaleXProperty,target,ms);
            Move(shrink,ScaleTransform.ScaleYProperty,target,ms);
        }
        void HistoryChanged(object sender,RoutedEventArgs e)
        {
            bool on=history.IsChecked==true;
            bool animate=Visible && e!=null;
            Move(tick,UIElement.OpacityProperty,on ? 1 : 0,animate && reduced ? 90 : 0);
            Move(tick,Shape.StrokeDashOffsetProperty,on ? 0 : 9,animate && on && !reduced ? 140 : 0);
        }
        internal void SetChecking(bool value)
        {
            checking=value;
            spinner.BeginAnimation(RotateTransform.AngleProperty,null);
            if(value && Visible && !reduced)
                spinner.BeginAnimation(RotateTransform.AngleProperty,
                    new DoubleAnimation(0,360,Ms(850)) {RepeatBehavior=RepeatBehavior.Forever});
        }
        void Settle()
        {
            SetMode(enabled,false);
            Move(stretch,ScaleTransform.ScaleXProperty,1,0);
            Move(shrink,ScaleTransform.ScaleXProperty,1,0);
            Move(shrink,ScaleTransform.ScaleYProperty,1,0);
            HistoryChanged(null,null);
            SetChecking(checking);
        }
        void PreferencesChanged(object sender,PropertyChangedEventArgs e)
        {
            if(disposed || e.PropertyName!="ClientAreaAnimation") return;
            reduced=!SystemParameters.ClientAreaAnimation;
            Settle();
        }
        void KeyboardFocus(object sender,KeyEventArgs e)
        {
            if(e.Key==Key.Tab || e.Key==Key.Space) window.Tag=Visibility.Visible;
        }
        void PointerFocus(object sender,MouseButtonEventArgs e) {window.Tag=Visibility.Collapsed;}
        void WindowStateChanged(object sender,EventArgs e) {Settle();}
        void VisibilityChanged(object sender,DependencyPropertyChangedEventArgs e) {Settle();}

        public void Dispose()
        {
            disposed=true;
            SetChecking(false);
            pressed.RemoveValueChanged(toggle,TogglePressed);
            pressed.RemoveValueChanged(check,CheckPressed);
            history.Checked-=HistoryChanged;
            history.Unchecked-=HistoryChanged;
            window.StateChanged-=WindowStateChanged;
            window.IsVisibleChanged-=VisibilityChanged;
            window.PreviewKeyDown-=KeyboardFocus;
            window.PreviewMouseDown-=PointerFocus;
            SystemParameters.StaticPropertyChanged-=PreferencesChanged;
        }
    }
}
